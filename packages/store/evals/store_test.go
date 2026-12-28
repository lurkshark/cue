package evals

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/lurkshark/cue/packages/store"
)

func Test_STO_001_OpenStoredFileAndDirectory(t *testing.T) {
	root := openRoot(t)
	must(t, root.Mkdir("child", 0o700))
	must(t, root.WriteFile("child/media", []byte("stored bytes"), 0o600))

	t.Run("open and read", func(t *testing.T) {
		dir, err := store.OpenDirectory(root, "child")
		must(t, err)
		defer dir.Close()
		file, err := store.OpenFile(dir, "media")
		must(t, err)
		defer file.Close()
		data, err := io.ReadAll(file)
		must(t, err)
		if string(data) != "stored bytes" {
			t.Errorf("opened file contains %q", data)
		}
	})

	t.Run("wrong type", func(t *testing.T) {
		checkRejectedFile(t, root, "child")
		checkRejectedDirectory(t, root, "child/media")
	})

	t.Run("symbolic links", func(t *testing.T) {
		symlink(t, root, "child/media", "linked-file")
		symlink(t, root, "child", "linked-directory")
		checkRejectedFile(t, root, "linked-file")
		checkRejectedDirectory(t, root, "linked-directory")
	})

	t.Run("missing names", func(t *testing.T) {
		file, err := store.OpenFile(root, "missing-file")
		if file != nil {
			file.Close()
		}
		wantError(t, err, fs.ErrNotExist)
		dir, err := store.OpenDirectory(root, "missing-directory")
		if dir != nil {
			dir.Close()
		}
		wantError(t, err, fs.ErrNotExist)
	})
}

func Test_STO_002_StageWritesReadOnlyFile(t *testing.T) {
	root := openRoot(t)
	must(t, store.Stage(root, "staged", writeText("first block", " and second block")))
	checkContents(t, root, "staged", "first block and second block")
	mode := stat(t, root, "staged").Mode()
	if !mode.IsRegular() || mode.Perm()&0o222 != 0 {
		t.Errorf("staged file has mode %v, want a read-only regular file", mode)
	}
}

func Test_STO_002_StagePreservesExistingAndCleansFailedWrite(t *testing.T) {
	root := openRoot(t)
	must(t, root.WriteFile("occupied", []byte("existing bytes"), 0o600))
	before := stat(t, root, "occupied")
	if err := store.Stage(root, "occupied", writeText("replacement")); err == nil {
		t.Error("staging over an existing name succeeded")
	}
	checkUnchanged(t, root, "occupied", before, "existing bytes")

	wrote := false
	err := store.Stage(root, "failed", func(file *os.File) error {
		if _, err := io.WriteString(file, "partial bytes"); err != nil {
			return err
		}
		wrote = true
		return errors.New("caller write failed")
	})
	if err == nil || !wrote {
		t.Errorf("Stage returned %v, wrote partial bytes = %v, want a failed caller write", err, wrote)
	}
	checkAbsent(t, root, "failed")
}

func Test_STO_003_PublishReportsCreationAndPreservesExistingName(t *testing.T) {
	const payload = "complete staged contents"
	root := openRoot(t)
	must(t, store.Stage(root, "staged", writeText(payload)))
	created, err := store.Publish(root, "staged", "final", digestOf(payload))
	if err != nil || !created {
		t.Fatalf("Publish = (%v, %v), want creation", created, err)
	}
	checkContents(t, root, "final", payload)
	before := stat(t, root, "final")

	must(t, root.WriteFile("duplicate", []byte(payload), 0o444))
	created, err = store.Publish(root, "duplicate", "final", digestOf(payload))
	if err != nil || created {
		t.Errorf("Publish duplicate = (%v, %v), want success without creation", created, err)
	}
	checkUnchanged(t, root, "final", before, payload)

	const other = "different staged contents"
	must(t, root.WriteFile("conflict", []byte(other), 0o444))
	checkPublishRefused(t, root, "conflict", "final", digestOf(other))
	checkUnchanged(t, root, "final", before, payload)
}

func Test_STO_003_PublishRefusesNonregularDestination(t *testing.T) {
	const payload = "complete staged contents"
	root := openRoot(t)

	t.Run("directory", func(t *testing.T) {
		must(t, root.WriteFile("staged-for-directory", []byte(payload), 0o444))
		must(t, root.Mkdir("final-directory", 0o700))
		must(t, root.WriteFile("final-directory/child", []byte("keep me"), 0o600))
		checkPublishRefused(t, root, "staged-for-directory", "final-directory", digestOf(payload))
		checkContents(t, root, "final-directory/child", "keep me")
	})
	t.Run("symlink to matching bytes", func(t *testing.T) {
		must(t, root.WriteFile("staged-for-link", []byte(payload), 0o444))
		must(t, root.WriteFile("target", []byte(payload), 0o444))
		symlink(t, root, "target", "final-link")
		checkPublishRefused(t, root, "staged-for-link", "final-link", digestOf(payload))
		checkLinkTarget(t, root, "final-link", "target")
		checkContents(t, root, "target", payload)
	})
}

func Test_STO_003_ConcurrentPublishOnlyShowsCompleteWinner(t *testing.T) {
	root := openRoot(t)
	payloads := []string{strings.Repeat("first publisher\n", 1<<15), strings.Repeat("second publisher\n", 1<<15)}
	type result struct {
		payload string
		created bool
		err     error
	}
	start := make(chan struct{})
	results := make(chan result, len(payloads))
	for index, payload := range payloads {
		must(t, root.WriteFile(fmt.Sprintf("stage-%d", index), []byte(payload), 0o444))
	}
	for index, payload := range payloads {
		name := fmt.Sprintf("stage-%d", index)
		go func() {
			<-start
			created, err := store.Publish(root, name, "final", digestOf(payload))
			results <- result{payload, created, err}
		}()
	}
	close(start)
	var winner string
	var losers int
	var readErr error
	for received := 0; received < len(payloads); {
		select {
		case outcome := <-results:
			received++
			switch {
			case outcome.created && outcome.err == nil && winner == "":
				winner = outcome.payload
			case !outcome.created && outcome.err != nil:
				losers++
			default:
				t.Errorf("unexpected publication outcome (%v, %v)", outcome.created, outcome.err)
			}
		default:
			if readErr == nil {
				contents, err := root.ReadFile("final")
				switch {
				case err == nil && string(contents) != payloads[0] && string(contents) != payloads[1]:
					readErr = fmt.Errorf("final name exposed incomplete or mixed contents (%d bytes)", len(contents))
				case err != nil && !errors.Is(err, fs.ErrNotExist):
					readErr = err
				}
			}
			runtime.Gosched()
		}
	}
	if readErr != nil {
		t.Error(readErr)
	}
	if winner == "" || losers != 1 {
		t.Fatal("want one successful creation and one refused publication")
	}
	checkContents(t, root, "final", winner)
}

func Test_STO_004_MeasureAndVerifyEntireFile(t *testing.T) {
	root := openRoot(t)
	prefix := strings.Repeat("0123456789abcdef", 1<<15)
	for _, tc := range []struct{ name, contents string }{
		{"empty", ""},
		{"many blocks", prefix + "a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			must(t, root.WriteFile(tc.name, []byte(tc.contents), 0o600))
			digest, size, err := store.Measure(root, tc.name, nil)
			must(t, err)
			if digest != digestOf(tc.contents) || size != int64(len(tc.contents)) {
				t.Errorf("Measure = (%q, %d), want (%q, %d)", digest, size, digestOf(tc.contents), len(tc.contents))
			}
			must(t, store.Verify(root, tc.name, digestOf(tc.contents)))
		})
	}
	must(t, root.WriteFile("damaged", []byte(prefix+"b"), 0o600))
	wantError(t, store.Verify(root, "damaged", digestOf(prefix+"a")), store.ErrDigestMismatch)
	wantError(t, store.Verify(root, "missing", digestOf("")), fs.ErrNotExist)
	_, _, err := store.Measure(root, "missing", nil)
	wantError(t, err, fs.ErrNotExist)
}

func Test_STO_004_MeasureStopsWithCallerError(t *testing.T) {
	root := openRoot(t)
	must(t, root.WriteFile("source", []byte(strings.Repeat("measure me", 1<<16)), 0o600))
	stop := errors.New("stop measurement")
	calls := 0
	_, _, err := store.Measure(root, "source", func() error {
		calls++
		return stop
	})
	wantError(t, err, stop)
	if calls != 1 {
		t.Errorf("check called %d times, want one call before stopping", calls)
	}
}

func Test_STO_005_CopyReturnsIndependentVerifiedBytes(t *testing.T) {
	source, dest := openRoot(t), openRoot(t)
	payload := strings.Repeat("copy source bytes\x00", 1<<15) + "last byte"
	must(t, source.WriteFile("original", []byte(payload), 0o600))
	size, err := store.Copy(context.Background(), source, "original", dest, "copy", digestOf(payload))
	must(t, err)
	if size != int64(len(payload)) {
		t.Errorf("Copy size = %d, want %d", size, len(payload))
	}
	checkContents(t, dest, "copy", payload)
	if os.SameFile(stat(t, source, "original"), stat(t, dest, "copy")) {
		t.Error("copy and original are the same file on disk")
	}
	must(t, source.WriteFile("original", []byte("damaged source"), 0o600))
	checkContents(t, dest, "copy", payload)
}

func Test_STO_005_CopyRejectsInvalidSourceAndCancellation(t *testing.T) {
	source := openRoot(t)
	const payload = "source bytes"
	must(t, source.WriteFile("original", []byte(payload), 0o600))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name, sourceName, digest string
		ctx                      context.Context
		want                     error
	}{
		{"digest mismatch", "original", digestOf("other bytes"), context.Background(), store.ErrDigestMismatch},
		{"canceled", "original", digestOf(payload), ctx, nil},
		{"missing source", "missing", digestOf(payload), context.Background(), fs.ErrNotExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest := openRoot(t)
			_, err := store.Copy(tc.ctx, source, tc.sourceName, dest, "copy", tc.digest)
			if tc.want != nil {
				wantError(t, err, tc.want)
			} else if err == nil {
				t.Error("canceled copy succeeded")
			}
			entries, err := fs.ReadDir(dest.FS(), ".")
			must(t, err)
			if len(entries) != 0 {
				t.Errorf("failed copy left destination entries %v", entries)
			}
		})
	}
}

func Test_STO_006_CopyPreservesExistingDestination(t *testing.T) {
	source := openRoot(t)
	const payload = "verified source"
	must(t, source.WriteFile("original", []byte(payload), 0o600))
	for _, tc := range []struct {
		name, contents string
		wantSuccess    bool
	}{
		{"matching digest", payload, true},
		{"different bytes", "verified sourcf", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest := openRoot(t)
			must(t, dest.WriteFile("copy", []byte(tc.contents), 0o600))
			before := stat(t, dest, "copy")
			size, err := store.Copy(context.Background(), source, "original", dest, "copy", digestOf(payload))
			if tc.wantSuccess {
				if err != nil || size != int64(len(payload)) {
					t.Errorf("Copy = (%d, %v), want (%d, nil)", size, err, len(payload))
				}
			} else if err == nil {
				t.Error("copy over different bytes succeeded")
			}
			checkUnchanged(t, dest, "copy", before, tc.contents)
		})
	}
}

func Test_STO_007_ReplaceSwitchesContentsAfterWrite(t *testing.T) {
	root := openRoot(t)
	const name = "cache"
	const old = "old complete contents"
	must(t, root.WriteFile(name, []byte(old), 0o644))
	err := store.Replace(root, name, func(file *os.File) error {
		if _, err := io.WriteString(file, "new "); err != nil {
			return err
		}
		current, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		if string(current) != old {
			return fmt.Errorf("name changed during the write: %q", current)
		}
		_, err = io.WriteString(file, "complete contents")
		return err
	})
	must(t, err)
	checkContents(t, root, name, "new complete contents")
	mode := stat(t, root, name).Mode()
	if runtime.GOOS != "windows" && (mode.Perm()&0o077 != 0 || mode.Perm()&0o400 == 0) {
		t.Errorf("replacement mode = %v, want contents readable only by the owner", mode)
	}
}

func Test_STO_007_ReplaceFailedWriteKeepsOldFile(t *testing.T) {
	root := openRoot(t)
	must(t, root.WriteFile("cache", []byte("old contents"), 0o600))
	before := stat(t, root, "cache")
	wrote := false
	err := store.Replace(root, "cache", func(file *os.File) error {
		if _, err := io.WriteString(file, "partial"); err != nil {
			return err
		}
		wrote = true
		return errors.New("caller write failed")
	})
	if err == nil || !wrote {
		t.Errorf("Replace returned %v, wrote partial bytes = %v, want a failed caller write", err, wrote)
	}
	checkUnchanged(t, root, "cache", before, "old contents")
}

func Test_STO_007_ReplaceRefusesLinksAndDirectories(t *testing.T) {
	root := openRoot(t)
	const old = "retained bytes"
	must(t, root.WriteFile("retained", []byte(old), 0o600))

	t.Run("symbolic link", func(t *testing.T) {
		symlink(t, root, "retained", "symbolic")
		if err := store.Replace(root, "symbolic", writeText("replacement")); err == nil {
			t.Error("replacing a symbolic link succeeded")
		}
		checkLinkTarget(t, root, "symbolic", "retained")
		checkContents(t, root, "retained", old)
	})
	t.Run("directory", func(t *testing.T) {
		must(t, root.Mkdir("directory", 0o700))
		must(t, root.WriteFile("directory/child", []byte("keep me"), 0o600))
		if err := store.Replace(root, "directory", writeText("replacement")); err == nil {
			t.Error("replacing a directory succeeded")
		}
		checkContents(t, root, "directory/child", "keep me")
	})
	t.Run("hard link", func(t *testing.T) {
		must(t, root.Link("retained", "hard"))
		before := stat(t, root, "retained")
		if err := store.Replace(root, "hard", writeText("replacement")); err == nil {
			t.Error("replacing a multiply linked file succeeded")
		}
		checkUnchanged(t, root, "hard", before, old)
		checkUnchanged(t, root, "retained", before, old)
	})
}

func openRoot(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	must(t, err)
	t.Cleanup(func() { must(t, root.Close()) })
	return root
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("error = %v, want %v", got, want)
	}
}

func checkRejectedFile(t *testing.T, root *os.Root, name string) {
	t.Helper()
	file, err := store.OpenFile(root, name)
	if file != nil {
		file.Close()
	}
	if err == nil || file != nil {
		t.Errorf("OpenFile(%q) = (%v, %v), want refusal", name, file, err)
	}
}

func checkRejectedDirectory(t *testing.T, root *os.Root, name string) {
	t.Helper()
	dir, err := store.OpenDirectory(root, name)
	if dir != nil {
		dir.Close()
	}
	if err == nil || dir != nil {
		t.Errorf("OpenDirectory(%q) = (%v, %v), want refusal", name, dir, err)
	}
}

func checkPublishRefused(t *testing.T, root *os.Root, stagedName, name, digest string) {
	t.Helper()
	created, err := store.Publish(root, stagedName, name, digest)
	if err == nil || created {
		t.Errorf("Publish to occupied name %q = (%v, %v), want refusal", name, created, err)
	}
}

func symlink(t *testing.T, root *os.Root, target, name string) {
	t.Helper()
	const windowsPrivilegeNotHeld = syscall.Errno(1314)
	err := root.Symlink(target, name)
	if runtime.GOOS == "windows" && errors.Is(err, windowsPrivilegeNotHeld) {
		t.Skip("creating symbolic links requires Windows privileges")
	}
	must(t, err)
}

func checkLinkTarget(t *testing.T, root *os.Root, name, want string) {
	t.Helper()
	target, err := root.Readlink(name)
	must(t, err)
	if target != want {
		t.Errorf("link %q points to %q, want %q", name, target, want)
	}
}

func stat(t *testing.T, root *os.Root, name string) fs.FileInfo {
	t.Helper()
	info, err := root.Lstat(name)
	must(t, err)
	return info
}

func checkUnchanged(t *testing.T, root *os.Root, name string, before fs.FileInfo, contents string) {
	t.Helper()
	after := stat(t, root, name)
	if !os.SameFile(before, after) || before.Mode() != after.Mode() || !before.ModTime().Equal(after.ModTime()) {
		t.Errorf("%q changed identity, mode, or modification time", name)
	}
	checkContents(t, root, name, contents)
}

func checkContents(t *testing.T, root *os.Root, name, want string) {
	t.Helper()
	contents, err := root.ReadFile(name)
	must(t, err)
	if string(contents) != want {
		t.Errorf("%q contents differ from expected bytes (got %d bytes, want %d)", name, len(contents), len(want))
	}
}

func checkAbsent(t *testing.T, root *os.Root, name string) {
	t.Helper()
	_, err := root.Lstat(name)
	wantError(t, err, fs.ErrNotExist)
}

func writeText(parts ...string) func(*os.File) error {
	return func(file *os.File) error {
		for _, part := range parts {
			if _, err := io.WriteString(file, part); err != nil {
				return err
			}
		}
		return nil
	}
}

func digestOf(contents string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))
}
