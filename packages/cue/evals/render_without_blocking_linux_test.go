package evals_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/lurkshark/cue/packages/cue"
	"golang.org/x/sys/unix"
)

var programCommandsDuringAudio = []struct {
	name, action string
	args         []string
}{
	{"program", "render", []string{"program"}},
	{"program check", "check", []string{"program", "--check"}},
	{"check program", "check", []string{"check", "program"}},
	{"render program", "render", []string{"render", "program"}},
	{"audit", "audit", []string{"check", "program", "--audit"}},
	{"cold audit", "audit", []string{"check", "program", "--audit", "--cold"}},
}

type programDuringAudioFixture struct {
	*auditProduction
	sourcePath string
	alternate  recordingView
}

func newProgramDuringAudioFixture(t *testing.T) programDuringAudioFixture {
	t.Helper()
	f := newAuditProduction(t, "integrated-scene@1")
	f.addScene(t, "01", "Watch", "Relay room", "Can you hear the signal?", false)
	f.addScene(t, "02", "Reply", "Hall", "It reached the hall.", false)
	firstBytes := wireReferenceWAV(60001, 5000)
	first := f.takeIn(t, "01", "watch", firstBytes)
	second := f.takeIn(t, "02", "reply", wireReferenceWAV(50000, -6000))
	alternate := f.takeIn(t, "02", "new-reply", wireReferenceWAV(53000, 4000))
	f.approve(t, first, second)
	f.read(t, "render", "program")
	return programDuringAudioFixture{f, storedRecording(t, f.root, firstBytes), alternate}
}

func (f programDuringAudioFixture) editDuringAudio(t *testing.T) <-chan rawAudioCommand {
	t.Helper()
	return startOfflineAudioCommand(f.root, f.cache, f.now, selectionArgs(
		"02", f.alternate.Ref, f.current.Revision, "Use the alternate reply with clearer words.")...)
}

func Test_CUE_311_ProgramAudioLeavesOtherCommandsAvailable(t *testing.T) {
	for _, command := range programCommandsDuringAudio {
		t.Run(command.name, func(t *testing.T) {
			f := newProgramDuringAudioFixture(t)
			start := f.current
			idle := f.read(t, "status")
			cache := f.cache
			if command.name != "program check" {
				cache = t.TempDir()
			}
			paused := pauseProgramAudio(t, f.root, cache, "", f.sourcePath, f.now, command.args...)
			status := startOfflineAudioCommand(f.root, f.cache, f.now, "status")
			if read, waiting := awaitDuringProgramAudio(t, status, "status read"); !waiting {
				assertEquivalentWorkflowResults(t, idle, read)
			}
			edit := f.editDuringAudio(t)
			changed, waiting := awaitDuringProgramAudio(t, edit, "take selection commit")
			if !waiting {
				f.current = assertSceneWrite(t, f.current, changed)
				read := startOfflineAudioCommand(f.root, f.cache, f.now, "takes", "02")
				if selected, delayed := awaitDuringProgramAudio(t, read, "read after commit"); !delayed {
					assertLedgerSuccess(t, paused.finish(t), start)
					assertEquivalentWorkflowResults(t, selected, f.read(t, "takes", "02"))
					return
				}
			}
			assertLedgerSuccess(t, paused.finish(t), start)
			if waiting {
				f.current = assertSceneWrite(t, f.current, (<-edit).decode(t))
			}
		})
	}
}

func Test_CUE_312_ProviderDeliveryPersistsDuringColdProgramAudio(t *testing.T) {
	relay := openRouterRelay(t)
	f, host := newSpendScene(t)
	local, wav := importReuseTake(t, &f.current, "01", "performance", "local-before-delivery", 5300)
	assertLedgerSuccess(t, host.call(t, "", "render", "program"), f.current)
	quote := host.issuePerformance(t, f.current)
	grant := grantOpenRouterQuote(t, host, f.current, quote, host.at.Add(30*time.Minute))
	const generation = "fixture-delivered-during-audio"
	reachedProvider, releaseProvider := make(chan struct{}, 1), make(chan struct{})
	defer func() {
		select {
		case <-releaseProvider:
		default:
			close(releaseProvider)
		}
	}()
	var calls atomic.Int64
	transport := priceTransport(func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) != 1 || req.Method != http.MethodPost ||
			req.URL.String() != "https://openrouter.ai/api/v1/audio/speech" ||
			req.Header.Get("Authorization") != "Bearer "+quoteEvalOpenRouterKey {
			return nil, errors.New("unexpected offline provider exchange")
		}
		reachedProvider <- struct{}{}
		<-releaseProvider
		return openRouterAudioResponse(relay, generation), nil
	})
	submit := startAudioCommand(host.root, host.playback.cache, host.at, quoteEvalOpenRouterKey, transport,
		"submit", quote.Quote, "--grant", grant.ID)
	select {
	case <-reachedProvider:
	case early := <-submit:
		t.Fatalf("submit finished before reaching the provider: %s", early.stdout)
	case <-time.After(programAudioDeadline):
		t.Fatal("submit did not reach the offline provider")
	}
	reserved := readSubmitJobs(t, host.call(t, "", "jobs"), f.current)
	if len(reserved) != 1 || reserved[0].Quote != quote.Quote || reserved[0].Status == "ready" ||
		reserved[0].HoldMicros == nil || *reserved[0].HoldMicros != grant.ReserveMicros {
		t.Fatalf("expected one reserved attempt before delivery, got %+v", reserved)
	}
	assertSpendBudget(t, host.call(t, "", "budget"), f.current, spendBudget{
		limit: spendFunds, held: grant.ReserveMicros, available: spendFunds - grant.ReserveMicros, pending: 1,
	})

	paused := pauseProgramAudio(t, host.root, host.playback.cache, "", storedRecording(t, host.root, wav), host.at,
		"check", "program", "--audit", "--cold")
	close(releaseProvider)
	result, waiting := awaitDuringProgramAudio(t, submit, "saving the delivered provider recording")
	paused.finish(t)
	if waiting {
		result = (<-submit).decode(t)
	}
	assertInterviewSuccess(t, result, f.current.Project)
	if calls.Load() != 1 {
		t.Errorf("provider received %d requests, want exactly one", calls.Load())
	}
	jobs := readSubmitJobs(t, host.call(t, "", "jobs"), result.projectIdentity)
	if len(jobs) != 1 || jobs[0].Ref != reserved[0].Ref || jobs[0].HoldMicros == nil || *jobs[0].HoldMicros != grant.ReserveMicros {
		t.Fatalf("expected one saved job with the original hold, got %+v", jobs)
	}
	job := assertReadyOpenRouterJob(t, host.call(t, "", "show", reserved[0].Ref), result.projectIdentity,
		reserved[0].Ref, quote, grant, generation)
	take := assertOpenRouterTake(t, host, result.projectIdentity, job, "01", relay)
	out := filepath.Join(t.TempDir(), "provider-response.mp3")
	assertLedgerSuccess(t, host.call(t, "", "export", take.Ref, out), result.projectIdentity)
	if data, err := os.ReadFile(out); err != nil || !bytes.Equal(data, relay) {
		t.Errorf("exported recording differs from the sole provider response, error %v", err)
	}
	assertSpendBudget(t, host.call(t, "", "budget"), result.projectIdentity, spendBudget{
		limit: spendFunds, held: grant.ReserveMicros, available: spendFunds - grant.ReserveMicros, pending: 1,
	})
	assertRecordingReport(t, result.projectIdentity, "01", host.call(t, "", "check", "01"), currentRecording("performance", local))
}

func Test_CUE_313_ProgramKeepsInputsAndFindingsFromItsStartingRevision(t *testing.T) {
	for _, command := range programCommandsDuringAudio {
		t.Run(command.name, func(t *testing.T) {
			f := newProgramDuringAudioFixture(t)
			start := f.current
			var control commandResult
			if command.action == "audit" {
				control = f.read(t, command.args...)
			} else {
				control = f.read(t, "check", "program")
			}
			paused := pauseProgramAudio(t, f.root, t.TempDir(), "", f.sourcePath, f.now, command.args...)
			edit := f.editDuringAudio(t)
			update, waiting := awaitDuringProgramAudio(t, edit, "committing new program input while its old audio is read")
			if !waiting {
				f.current = assertSceneWrite(t, start, update)
			}
			result := paused.finish(t)
			if waiting {
				f.current = assertSceneWrite(t, start, (<-edit).decode(t))
			}
			assertLedgerSuccess(t, result, start)
			if command.action == "audit" {
				report := readDeliveryAudit(t, start, result)
				if want := readDeliveryAudit(t, start, control); !reflect.DeepEqual(report, want) {
					t.Errorf("audit inputs, audio or findings changed during its run: got %s, want %s", result.body, control.body)
				}
				freshResult := f.reopen(t, command.args...)
				fresh := readDeliveryAudit(t, f.current, freshResult)
				assertAuditFinding(t, fresh, "OBSOLETE_SELECTION", "scene:02", "render")
				if command.name == "cold audit" {
					assertAuditFinding(t, fresh, "COLD_MISMATCH", report.Master.Ref, "render")
				}
				return
			}
			var want, have programManifest
			requireOK(t, json.Unmarshal(control.body, &want))
			if command.action == "check" {
				requireOK(t, json.Unmarshal(result.body, &have))
			} else {
				var saved programRender
				requireOK(t, json.Unmarshal(result.body, &saved))
				have = saved.Manifest
				f.exportArtifact(t, saved.programArtifact)
				shown := f.read(t, "show", "program")
				if editorialField[string](t, shown.body, "ref") != saved.Ref ||
					!editorialField[bool](t, shown.body, "stale") ||
					!reflect.DeepEqual(editorialField[programManifest](t, shown.body, "manifest"), have) {
					t.Errorf("the completed old render did not reopen as stale: %s", shown.body)
				}
			}
			if !reflect.DeepEqual(have, want) || have.InputRevision != start.Revision {
				t.Errorf("program audio and chapters must match the starting revision: got %+v, want %+v", have, want)
			}
			fresh := f.read(t, "check", "program")
			if editorialField[string](t, fresh.body, "digest") == want.Digest {
				t.Error("the fixture edit must change the audio for a fresh program check")
			}
		})
	}
}

func Test_CUE_314_ProgramTemporaryDataIsPrivateAndRemoved(t *testing.T) {
	for _, tc := range []struct {
		name, diagnostic string
		args             []string
	}{
		{"successful check", "", []string{"check", "program"}},
		{"mastering failure", "MASTER_PEAK_LIMIT", []string{"render", "program", "--peak-limit", "-30"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newProgramDuringAudioFixture(t)
			scratch, cache := t.TempDir(), t.TempDir()
			before := snapshotTree(t, f.root)
			paused := pauseProgramAudio(t, f.root, cache, scratch, f.sourcePath, f.now, tc.args...)
			assertPrivateAudioScratch(t, scratch, nil)
			assertPrivateAudioScratch(t, cache, nil)
			assertPrivateAudioScratch(t, f.root, before)
			// A completed write while audio is stopped ensures that this run
			// also exercises cleanup when project data may need to be copied.
			update := startOfflineAudioCommand(f.root, f.cache, f.now, "budget", "--set", "7000")
			budget, waiting := awaitDuringProgramAudio(t, update, "committing project data during the temporary-data check")
			result := paused.finish(t)
			if waiting {
				budget = (<-update).decode(t)
			}
			assertSpendBudget(t, budget, f.current, spendBudget{limit: 7000, available: 7000})
			if tc.diagnostic == "" {
				assertLedgerSuccess(t, result, f.current)
			} else {
				assertProgramRejection(t, result, tc.diagnostic, "program")
			}
			assertOnlyAudioScratchRoot(t, scratch)
			assertOnlyAudioScratchRoot(t, cache)
			after := snapshotTree(t, f.root)
			for path := range after {
				if path == filepath.Join(f.root, ".cue", "catalog.sqlite-wal") ||
					path == filepath.Join(f.root, ".cue", "catalog.sqlite-shm") {
					continue // SQLite's live catalog sidecars are not a temporary project copy.
				}
				if _, existed := before[path]; !existed {
					t.Errorf("program operation left a new project path %q", path)
				}
			}
		})
	}
}

func assertPrivateAudioScratch(t *testing.T, root string, baseline map[string]treeEntry) {
	t.Helper()
	// Do not count the test-created root itself as the program's protection.
	privateDirs := make(map[string]bool)
	requireOK(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		privateParent := privateDirs[filepath.Dir(path)]
		// A file can be wider than 0600 if a directory created by the
		// command prevents other users from reaching it.
		privateDirs[path] = privateParent || (entry.IsDir() && info.Mode().Perm()&0o077 == 0)
		if _, existed := baseline[path]; !existed && !privateDirs[path] && info.Mode().Perm()&0o044 != 0 {
			t.Errorf("program temporary entry is readable by another user: %q, %v", path, info.Mode())
		}
		return nil
	}))
}

func assertOnlyAudioScratchRoot(t *testing.T, root string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	requireOK(t, err)
	if len(entries) != 0 {
		t.Errorf("program operation left temporary entries in %q: %v", root, entries)
	}
}

type rawAudioCommand struct {
	status         int
	stdout, stderr []byte
}

func (raw rawAudioCommand) decode(t *testing.T) commandResult {
	t.Helper()
	return decodePlaybackResult(t, raw.status, raw.stdout, raw.stderr)
}

func startOfflineAudioCommand(root, cache string, at time.Time, args ...string) <-chan rawAudioCommand {
	return startAudioCommand(root, cache, at, "", playbackOfflineTransport{}, args...)
}

func startAudioCommand(root, cache string, at time.Time, key string, transport http.RoundTripper, args ...string) <-chan rawAudioCommand {
	done := make(chan rawAudioCommand, 1)
	go func() {
		var stdout, stderr bytes.Buffer
		status := cue.RunWith(append([]string{"--project", root}, args...), strings.NewReader(""), &stdout, &stderr,
			func(name string) string {
				if name == "OPENROUTER_API_KEY" {
					return key
				}
				return playbackEnv(cache)(name)
			}, func() time.Time { return at }, transport)
		done <- rawAudioCommand{status, stdout.Bytes(), stderr.Bytes()}
	}()
	return done
}

const programAudioDeadline = 3 * time.Second

func awaitDuringProgramAudio(t *testing.T, done <-chan rawAudioCommand, action string) (commandResult, bool) {
	t.Helper()
	select {
	case result := <-done:
		return result.decode(t), false
	case <-time.After(programAudioDeadline):
		t.Errorf("%s stalled with the program paused at a retained audio read", action)
		return commandResult{}, true
	}
}

const pausedProgramAudioMode = "--cue-paused-program-audio"

func init() {
	if len(os.Args) < 5 || os.Args[1] != pausedProgramAudioMode {
		return
	}
	// Keep the facade on the thread spawned under ptrace. Only that thread
	// needs tracing, even when the Go runtime starts housekeeping threads.
	runtime.LockOSThread()
	cache := os.Args[2]
	at, err := strconv.ParseInt(os.Args[3], 10, 64)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	getenv := func(name string) string {
		if name == "CUE_NO_CACHE" && os.Getenv("CUE_AUDIO_EVAL_NO_CACHE") == "1" {
			return "1"
		}
		return playbackEnv(cache)(name)
	}
	os.Exit(cue.RunWith(os.Args[4:], strings.NewReader(""), os.Stdout, os.Stderr, getenv,
		func() time.Time { return time.UnixMilli(at) }, playbackOfflineTransport{}))
}

type pausedAudioProgram struct {
	cmd            *exec.Cmd
	stdout, stderr *os.File
	finished       bool
}

// Stop the child at the first real payload read of a retained audio fixture.
// This keeps audio in progress until explicitly released without sleeping for
// an assumed decoder duration, inserting a product test hook, or altering the
// retained media. The public command is unchanged.
func pauseProgramAudio(t *testing.T, root, cache, scratch, source string, at time.Time, args ...string) *pausedAudioProgram {
	t.Helper()
	return pauseBeforeRead(t, root, cache, scratch, source, at, []uint64{unix.SYS_READ, unix.SYS_PREAD64}, args...)
}

func pauseBeforeRead(t *testing.T, root, cache, scratch, source string, at time.Time, calls []uint64, args ...string) *pausedAudioProgram {
	t.Helper()
	binary, err := os.Executable()
	requireOK(t, err)
	dir := t.TempDir()
	stdout, err := os.Create(filepath.Join(dir, "stdout"))
	requireOK(t, err)
	stderr, err := os.Create(filepath.Join(dir, "stderr"))
	requireOK(t, err)
	t.Cleanup(func() {
		stdout.Close()
		stderr.Close()
	})
	argv := append([]string{pausedProgramAudioMode, cache, strconv.FormatInt(at.UnixMilli(), 10), "--project", root}, args...)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, binary, argv...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &unix.SysProcAttr{Ptrace: true}
	if scratch != "" {
		cmd.Env = append(os.Environ(), "TMPDIR="+scratch, "CUE_AUDIO_EVAL_NO_CACHE=1")
	}
	runtime.LockOSThread()
	if err := cmd.Start(); err != nil {
		runtime.UnlockOSThread()
		t.Fatal(err)
	}
	paused := &pausedAudioProgram{cmd: cmd, stdout: stdout, stderr: stderr}
	t.Cleanup(func() {
		if !paused.finished {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			runtime.UnlockOSThread()
		}
	})
	pid := cmd.Process.Pid
	var status unix.WaitStatus
	wait := func() {
		t.Helper()
		for {
			_, err = unix.Wait4(pid, &status, 0, nil)
			if !errors.Is(err, unix.EINTR) {
				break
			}
		}
		requireOK(t, err)
		if !status.Stopped() {
			paused.finished = true
			_ = cmd.Wait()
			runtime.UnlockOSThread()
			t.Fatalf("program exited before the expected read of %s: status %v, stdout %s, stderr %s",
				source, status, readAudioCapture(t, stdout), readAudioCapture(t, stderr))
		}
	}
	wait() // The exec stop precedes the first instruction of the child.
	requireOK(t, unix.PtraceSetOptions(pid, unix.PTRACE_O_TRACESYSGOOD))
	var delivered int
	for {
		requireOK(t, unix.PtraceSyscall(pid, delivered))
		wait()
		switch status.StopSignal() {
		case unix.SIGTRAP | 0x80:
			if readingPath(t, pid, source, calls) {
				return paused
			}
			delivered = 0
		default:
			delivered = int(status.StopSignal())
		}
	}
}

func readingPath(t *testing.T, pid int, source string, calls []uint64) bool {
	t.Helper()
	// Kernel layout of ptrace_syscall_info through the syscall entry union.
	var info struct {
		op                 uint8
		_                  [3]uint8
		arch               uint32
		instruction, stack uint64
		number             uint64
		args               [6]uint64
	}
	_, _, errno := unix.Syscall6(unix.SYS_PTRACE, unix.PTRACE_GET_SYSCALL_INFO,
		uintptr(pid), unsafe.Sizeof(info), uintptr(unsafe.Pointer(&info)), 0, 0)
	if errno != 0 {
		t.Fatalf("observe paused audio subprocess syscall: %v", errno)
	}
	if info.op != unix.PTRACE_SYSCALL_INFO_ENTRY || !slices.Contains(calls, info.number) {
		return false
	}
	path, err := os.Readlink(fmt.Sprintf("/proc/%d/fd/%d", pid, info.args[0]))
	return err == nil && path == source
}

func (paused *pausedAudioProgram) finish(t *testing.T) commandResult {
	t.Helper()
	requireOK(t, unix.PtraceDetach(paused.cmd.Process.Pid))
	runtime.UnlockOSThread()
	paused.finished = true
	status := 0
	var exit *exec.ExitError
	if err := paused.cmd.Wait(); errors.As(err, &exit) {
		status = exit.ExitCode()
	} else {
		requireOK(t, err)
	}
	return decodePlaybackResult(t, status, readAudioCapture(t, paused.stdout), readAudioCapture(t, paused.stderr))
}

func readAudioCapture(t *testing.T, file *os.File) []byte {
	t.Helper()
	body, err := os.ReadFile(file.Name())
	requireOK(t, err)
	return body
}
