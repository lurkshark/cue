//go:build linux

package evals_test

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func watchOutsideStorageAccess(t *testing.T, paths ...string) func() {
	t.Helper()
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	requireOK(t, err)
	t.Cleanup(func() { requireOK(t, unix.Close(fd)) })
	const access = unix.IN_OPEN | unix.IN_ACCESS
	watches := make(map[int]string, len(paths))
	for _, path := range paths {
		watch, err := unix.InotifyAddWatch(fd, path, access)
		requireOK(t, err)
		watches[watch] = path
	}
	return func() {
		t.Helper()
		var events [4096]byte
		for {
			count, err := unix.Read(fd, events[:])
			switch {
			case errors.Is(err, unix.EAGAIN):
				return
			case errors.Is(err, unix.EINTR):
				continue
			}
			requireOK(t, err)
			for offset := 0; offset < count; {
				event := events[offset:]
				watch := int(int32(binary.NativeEndian.Uint32(event)))
				mask := binary.NativeEndian.Uint32(event[4:])
				nameBytes := binary.NativeEndian.Uint32(event[12:])
				if mask&unix.IN_Q_OVERFLOW != 0 {
					t.Fatal("outside storage access watch overflowed")
				}
				if mask&access != 0 {
					t.Errorf("storage opened or read outside its data directories at %q", watches[watch])
				}
				offset += unix.SizeofInotifyEvent + int(nameBytes)
			}
		}
	}
}

func Test_CUE_660_BackupVerifiesRecordingBytesWrittenAfterCopyBegins(t *testing.T) {
	root := recordingProject(t, "integrated-scene@2", "")
	const frames = 48_000 * 52
	const recordingBytes = 44 + 4*frames
	var originals []string
	for i := range 4 {
		id := fmt.Sprintf("backup-take-%d", i)
		input := filepath.Join(t.TempDir(), id+".wav")
		file, err := os.Create(input)
		requireOK(t, err)
		_, err = file.Write(recordingWAVHeader(48_000, 2, frames))
		requireOK(t, err)
		_, err = file.WriteAt([]byte{byte(i + 1)}, recordingBytes-1)
		requireOK(t, err)
		requireOK(t, file.Close())
		before := deliveryProjectFiles(t, root)
		commitRecording(t, root, "07", "performance", id, input)
		originals = append(originals, fileWithNewWAV(t, root, before)...)
		requireOK(t, os.Remove(input))
	}

	parent := t.TempDir()
	target := filepath.Join(parent, "backup")
	child := newLongDelivery(t, root, "storage", "--backup", target)
	child.command.Env = append(child.command.Environ(), "TMPDIR="+parent)
	child.start(t)
	pid := child.command.Process.Pid
	ticker := time.NewTicker(250 * time.Microsecond)
	defer ticker.Stop()
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	for backupStagedRecordingBytes(t, parent) == 0 {
		select {
		case <-child.finished:
			t.Fatalf("backup stopped before writing any staged recording bytes: %s", child.wait(t).result.body)
		case <-timeout.C:
			t.Fatal("backup did not start writing staged recording bytes")
		case <-ticker.C:
		}
	}
	requireOK(t, child.command.Process.Signal(unix.SIGSTOP))
	waitForDeliveryStop(t, pid)
	if staged := backupStagedRecordingBytes(t, parent); staged >= int64(len(originals)*recordingBytes) {
		t.Fatalf("backup reached %d staged bytes before source fault injection", staged)
	}
	// The staged bytes prove writing has started. There are still original
	// recording bytes to write, so change the tail of each retained source.
	for _, path := range originals {
		file, err := os.OpenFile(path, os.O_WRONLY, 0)
		requireOK(t, err)
		_, err = file.WriteAt([]byte{0x7f}, recordingBytes-1)
		requireOK(t, err)
		requireOK(t, file.Close())
	}
	requireOK(t, child.command.Process.Signal(unix.SIGCONT))
	select {
	case <-child.finished:
	case <-timeout.C:
		t.Fatal("backup did not finish after source bytes changed")
	}
	result := child.wait(t).result
	if result.status == 0 {
		// A backup may finish using intact bytes already buffered by the writer.
		successJSON[json.RawMessage](t, result)
		verified := storageAt(t, target, previewTime, "--verify")
		successJSON[json.RawMessage](t, verified)
		if containsDeliveryRecord(verified.body, func(row map[string]any) bool {
			return row["path"] != nil && (containsValue(row, "missing") || containsValue(row, "damaged"))
		}) {
			t.Errorf("backup published damaged or missing bytes after the source changed: %s", verified.body)
		}
		return
	}
	scriptFailure(t, result, "")
	assertNoBackupPublished(t, parent, target)
}

func backupStagedRecordingBytes(t *testing.T, parent string) int64 {
	t.Helper()
	var total int64
	requireOK(t, filepath.WalkDir(parent, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || info.Size() < 44 {
			return err
		}
		file, err := os.Open(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		var header [12]byte
		_, readErr := io.ReadFull(file, header[:])
		closeErr := file.Close()
		if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
			return closeErr
		}
		if readErr == nil && string(header[:4]) == "RIFF" && string(header[8:]) == "WAVE" {
			total += info.Size()
		}
		return errors.Join(readErr, closeErr)
	}))
	return total
}
