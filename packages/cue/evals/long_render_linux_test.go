//go:build linux

package evals_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/cue"
)

func deliveryPeakRSS(state *os.ProcessState) int64 {
	return state.SysUsage().(*syscall.Rusage).Maxrss * 1024
}

// Presence of an open source FD establishes that the command has already
// captured its inputs, without assumptions about how long decoding takes.
func pauseDeliveryAtSource(t *testing.T, job *longDeliveryProcess, sources []string) {
	t.Helper()
	pid := job.command.Process.Pid
	fds := fmt.Sprintf("/proc/%d/fd", pid)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-job.finished:
			t.Fatalf("audio command completed before opening the source: %s", job.stdout.Bytes())
		default:
		}
		entries, _ := os.ReadDir(fds)
		for _, entry := range entries {
			path, err := os.Readlink(filepath.Join(fds, entry.Name()))
			if err != nil {
				continue
			}
			for _, source := range sources {
				if path == source {
					requireOK(t, job.command.Process.Signal(syscall.SIGSTOP))
					waitForDeliveryStop(t, pid)
					return
				}
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("could not observe process %d reading a retained original", pid)
}

func waitForDeliveryStop(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		body, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		if err == nil && strings.Contains(string(body), "\nState:\tT") {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("audio process %d failed to stop mid-computation", pid)
}

func commitSharedProgramRecording(t *testing.T, root, path string, count int) {
	t.Helper()
	code := fmt.Sprintf(`for i in range(7, %d):
    id = str(i)
    if i < 10:
        id = "0" + id
    project.scene(id).add_take("performance", files["chapter"].audio, id="chapter-" + id)`, count+7)
	staged := saveRecordingScript(t, root, "", code, "chapter="+path)
	receiptOf(t, applyAt(t, root, previewTime, staged.ID, "Use the same synthetic recording in each chapter"))
}

func quietDeliveryWAV(t *testing.T, seconds int) string {
	t.Helper()
	return writeListeningSignal(t, t.TempDir(), "quiet.wav", 48_000, 2, 48_000*seconds,
		func(frame, channel int) int16 {
			// An early quiet peak lets the exact peak meter skip interpolation
			// for the lower-level signal that occupies the rest of the fixture.
			if frame < 2048 {
				return int16((frame%48 - 24) * (136 - 26*channel))
			}
			return int16((frame%48 - 24) * (25 - 9*channel))
		})
}

func concurrentAudioFixture(t *testing.T) (string, []string) {
	t.Helper()
	root := programFixture(t, 2)
	path := quietDeliveryWAV(t, 15)
	commitSharedProgramRecording(t, root, path, 2)
	bytes, err := os.ReadFile(path)
	requireOK(t, err)
	return root, findRetainedAudio(t, root, bytes)
}

func commandDuringDelivery(t *testing.T, root string, args ...string) commandResult {
	t.Helper()
	command := newLongDelivery(t, root, args...)
	command.start(t)
	select {
	case <-command.finished:
		return command.wait(t).result
	case <-time.After(5 * time.Second):
		t.Fatalf("%s could not complete while audio was paused", args[0])
		return commandResult{}
	}
}

func Test_CUE_555_ReadAndApplyCompleteDuringAudioWork(t *testing.T) {
	for _, target := range []string{"program", "scene:07"} {
		for _, verb := range []string{"check", "render", "listen"} {
			t.Run(verb+"/"+target, func(t *testing.T) {
				root, sources := concurrentAudioFixture(t)
				args := []string{verb, target}
				if verb == "listen" {
					args = append(args, "--stereo")
				}
				assertProjectWorkDuringAudio(t, root, sources, args)
			})
		}
	}
	t.Run("cold check of a saved render", func(t *testing.T) {
		root, sources := concurrentAudioFixture(t)
		rendered := runLongDelivery(t, root, "render", "program").result
		saved := readDeliverySummary(t, rendered)
		ref := programRenderRef(t, rendered)
		cold := assertProjectWorkDuringAudio(t, root, sources, []string{"check", ref, "--cold"})
		assertColdDeliveryDigest(t, cold, saved.Digest)
	})
}

func Test_CUE_555_ProviderRecordingArrivesDuringAudioWork(t *testing.T) {
	requireScriptHelp(t, "", "submit", "submit-orders")
	listeningCache(t)
	path := quietDeliveryWAV(t, 15)
	local, err := os.ReadFile(path)
	requireOK(t, err)
	providerAudio, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)

	// Each order belongs to its own fixture so that every route receives a
	// new provider response while computing audio.
	for _, verb := range []string{"check", "render", "listen"} {
		t.Run(verb, func(t *testing.T) {
			// Scene 07 supplies local audio. Scene 08 is unrecorded and uses
			// a synthetic Drama voice ID, so the order needs no reference.
			root := recordingProject(t, "layered-scene@2", "")
			commitIntake(t, root, `project.voice("keeper").set_provider_voice("offline-keeper")`+"\n"+
				addProgramScene("08", ""), "Write an independent chapter for the provider order")
			commitRecording(t, root, "07", "performance", "long-local", path)
			sources := findRetainedAudio(t, root, local)
			_, prepared := preview(t, root, previewTime, `requests = production.compile(project.scene("08"))
report(production.order(requests, label="Offline arrival").summary())`)
			if len(prepared.Reports) != 1 {
				t.Fatalf("preparing a single recording order returned %+v", prepared.Reports)
			}
			var order struct{ ID string }
			requireOK(t, json.Unmarshal(prepared.Reports[0], &order))
			if order.ID == "" {
				t.Fatalf("committed requests did not produce a saved order: %s", prepared.Reports[0])
			}
			successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "", "budget", "1000000"))
			successJSON[json.RawMessage](t, callScript(t, root, "", previewTime, "",
				"grant", order.ID, "--reserve", "1000000", "--reason", "Authorize the single synthetic order"))
			const selected = `project.scene("08").take("performance")`
			if take := evalAt[json.RawMessage](t, root, previewTime, selected); string(take) != "null" {
				t.Fatalf("the provider scene already has a recording: %s", take)
			}

			args := []string{verb, "scene:07"}
			if verb == "listen" {
				args = append(args, "--stereo")
			}
			job := newLongDelivery(t, root, args...)
			job.start(t)
			pauseDeliveryAtSource(t, job, sources)

			submitted := submitSyntheticRecording(t, root, order.ID, providerAudio)
			response := successJSON[struct{ Parts []struct{ State string } }](t, submitted)
			if len(response.Parts) != 1 || response.Parts[0].State != "recorded" {
				t.Fatalf("provider submission must finish its only part while %s is paused: %s", verb, submitted.body)
			}
			facts := evalValue[[]string](t, commandDuringDelivery(t, root, "eval", "["+selected+".ref, "+selected+".digest]"))
			if len(facts) != 2 || !strings.HasPrefix(facts[0], "take:") || facts[1] != bytesDigest(providerAudio) {
				t.Fatalf("provider recording must be selected and retained while %s is paused, got %v", verb, facts)
			}
			page := decodeListeningPage(t, commandDuringDelivery(t, root, "listen", facts[0], "--stereo"))
			if len(playbackWAV(t, page.Audio).PCM) == 0 {
				t.Fatal("the new provider take should already be playable")
			}
			requireOK(t, job.command.Process.Signal(syscall.SIGCONT))
			successJSON[json.RawMessage](t, job.wait(t).result)
		})
	}
}

func submitSyntheticRecording(t *testing.T, root, order string, audio []byte) commandResult {
	t.Helper()
	const fakeKey = "offline-arrival-key"
	const speech = "https://openrouter.ai/api/v1/audio/speech"
	type submission struct {
		status         int
		stdout, stderr []byte
		requests       int32
	}
	finished := make(chan submission, 1)
	go func() {
		var stdout, stderr bytes.Buffer
		// This order contains one part. The adapter accepts speech responses
		// without a generation ID, so no billing request is needed.
		var requests atomic.Int32
		transport := offlineTransport(func(req *http.Request) (*http.Response, error) {
			requests.Add(1)
			if req.Method != http.MethodPost || req.URL.String() != speech || req.Header.Get("Authorization") != "Bearer "+fakeKey {
				return nil, fmt.Errorf("unexpected offline request: %s %s", req.Method, req.URL.Redacted())
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"audio/mpeg"}},
				ContentLength: int64(len(audio)), Body: io.NopCloser(bytes.NewReader(audio))}, nil
		})
		getenv := func(name string) string {
			if name == "OPENROUTER_API_KEY" {
				return fakeKey
			}
			return ""
		}
		status := cue.RunWith([]string{"--project", root, "submit", order}, strings.NewReader(""),
			&stdout, &stderr, getenv, func() time.Time { return previewTime }, transport)
		finished <- submission{status, stdout.Bytes(), stderr.Bytes(), requests.Load()}
	}()
	select {
	case got := <-finished:
		if got.requests != 1 {
			t.Fatalf("submit must make one offline provider request, made %d: %s", got.requests, got.stdout)
		}
		return decodeCommand(t, got.status, got.stdout, got.stderr)
	case <-time.After(5 * time.Second):
		t.Fatal("provider submit did not complete while audio was paused")
		return commandResult{}
	}
}

func assertProjectWorkDuringAudio(t *testing.T, root string, sources []string, args []string) commandResult {
	t.Helper()
	old := callInNewProcess(t, root, previewTime, "eval", "project.title")
	const incomingEdit = `scene = project.scene("08")
take = scene.add_take("performance", files["incoming"].audio, id="arriving-take")
scene.select_take("performance", take)
`
	incoming := writeListeningSignal(t, t.TempDir(), "arriving.wav", 48_000, 2, 48_000, stereoTone(950, 750, 950))
	apply := saveRecordingScript(t, root, "", incomingEdit+titleEdit("A new title during audio work"), "incoming="+incoming)
	scratch := t.TempDir()
	job := newLongDelivery(t, root, args...)
	job.command.Env = append(job.command.Env, "TMPDIR="+scratch)
	job.start(t)
	pauseDeliveryAtSource(t, job, sources)
	validateDeliveryScratch(t, scratch)

	read := commandDuringDelivery(t, root, "eval", "project.title")
	if read.projectIdentity != old.projectIdentity || evalValue[string](t, old) != evalValue[string](t, read) {
		t.Errorf("concurrent read changed from %s to %s", old.body, read.body)
	}
	edited := commandDuringDelivery(t, root, "apply", apply.ID, "--reason", "Commit an edit and its newly arrived recording during audio computation")
	receipt, _ := receiptOf(t, edited)
	if receipt.Revision == old.Revision {
		t.Fatal("concurrent apply should produce another project revision")
	}
	const projectFacts = `[project.title, project.scene("08").take("performance").ref]`
	got := evalValue[[]string](t, commandDuringDelivery(t, root, "eval", projectFacts))
	if !reflect.DeepEqual(got, []string{"A new title during audio work", "take:arriving-take"}) {
		t.Errorf("concurrent command did not commit the edit and select the incoming take, got %v", got)
	}
	requireOK(t, job.command.Process.Signal(syscall.SIGCONT))
	result := job.wait(t).result
	successJSON[json.RawMessage](t, result)
	remaining, err := os.ReadDir(scratch)
	requireOK(t, err)
	if len(remaining) != 0 {
		t.Errorf("project snapshot files remain after %s: %v", args[0], remaining)
	}
	return result
}

func Test_CUE_556_ConcurrentEditDoesNotChangeTheStartedRevision(t *testing.T) {
	for _, verb := range []string{"check", "render"} {
		t.Run(verb+"/program", func(t *testing.T) {
			assertDeliverySnapshot(t, verb, []string{"program"})
		})
		t.Run(verb+"/scene and program", func(t *testing.T) {
			assertDeliverySnapshot(t, verb, []string{"scene:07", "program"})
		})
	}
}

func assertDeliverySnapshot(t *testing.T, verb string, targets []string) {
	t.Helper()
	root, sources := concurrentAudioFixture(t)
	before := deliveryProjectFiles(t, root)
	control := runLongDelivery(t, root, "check", "program").result
	expected := readDeliverySummary(t, control)
	// Keep the historical control but remove finished parts before the
	// overlap, so a warm check cannot finish before reaching the source.
	for path := range deliveryProjectFiles(t, root) {
		if !before[path] {
			requireOK(t, os.Remove(path))
		}
	}
	_, previewed := preview(t, root, previewTime, programScript+`program.set_gap(before="08", ms=375)`)
	apply := onlyChange(t, previewed)
	job := newLongDelivery(t, root, append([]string{verb}, targets...)...)
	job.start(t)
	pauseDeliveryAtSource(t, job, sources)
	edited := commandDuringDelivery(t, root, "apply", apply.ID, "--reason", "Change the program while audio is paused")
	receipt, _ := receiptOf(t, edited)
	current := receipt.Revision
	if current == control.Revision {
		t.Fatal("the concurrent arrangement edit should create a new revision")
	}
	requireOK(t, job.command.Process.Signal(syscall.SIGCONT))
	result := job.wait(t).result
	if result.projectIdentity != control.projectIdentity {
		t.Errorf("%s should return starting revision %s, got %s", verb, control.Revision, result.Revision)
	}
	if len(targets) > 1 {
		response := successJSON[struct {
			Checks, Renders []json.RawMessage
		}](t, result)
		list := response.Checks
		if verb == "render" {
			list = response.Renders
		}
		if len(list) != 2 {
			t.Fatalf("%s should return both requested references, got %s", verb, result.body)
		}
		scene := decodeCommand(t, 0, list[0], nil)
		if scene.projectIdentity != control.projectIdentity {
			t.Errorf("%s of the first reference should use revision %s, got %s", verb, control.Revision, scene.Revision)
		}
		result = decodeCommand(t, 0, list[1], nil)
	}
	got := readDeliverySummary(t, result)
	if result.projectIdentity != control.projectIdentity || deliveryResultRevision(t, result) != control.Revision ||
		!reflect.DeepEqual(got, expected) {
		t.Errorf("%s should describe the starting revision %s and its audio, got revision %s and digest %s", verb, control.Revision, result.Revision, got.Digest)
	}

	if verb == "render" {
		ref := programRenderRef(t, result)
		completed := successJSON[struct{ Stale *bool }](t, result)
		if completed.Stale == nil || !*completed.Stale {
			t.Errorf("concurrent render %s should return stale=true at completion", ref)
		}
		stored := evalAt[struct {
			Stale    bool
			Revision string
			Frames   int
		}](t, root, previewTime, renderExpression(ref))
		if !stored.Stale || stored.Revision != control.Revision || stored.Frames != expected.Frames {
			t.Errorf("saved concurrent render %s should stay addressable with starting audio and stale=true, got %+v", ref, stored)
		}
	}
	now := runLongDelivery(t, root, "check", "program").result
	next := readDeliverySummary(t, now)
	if now.Revision != current || next.Frames != expected.Frames+375*48 || next.Digest == expected.Digest {
		t.Errorf("current check should reflect the committed gap at revision %s, got %s and %+v", current, now.Revision, next)
	}
}

func Test_CUE_557_ProgressContinuesDuringLongAudioWork(t *testing.T) {
	const scenes = 8
	root := programFixture(t, scenes)
	commitSharedProgramRecording(t, root, quietDeliveryWAV(t, 90), scenes)
	before := deliveryProjectFiles(t, root)
	for _, verb := range []string{"check", "render"} {
		t.Run(verb, func(t *testing.T) {
			run := runLongDelivery(t, root, verb, "program")
			readDeliverySummary(t, run.result)
			t.Logf("%s processed 12 minutes of audio in %s", verb, run.ended.Sub(run.started).Round(time.Millisecond))
			assertDeliveryProgress(t, run)
		})
		for path := range deliveryProjectFiles(t, root) {
			if !before[path] {
				requireOK(t, os.Remove(path))
			}
		}
	}
}

func Test_CUE_559_OneHourFortyScenesUnder512MiB(t *testing.T) {
	root := programFixture(t, 40)
	path := quietDeliveryWAV(t, 90)
	commitSharedProgramRecording(t, root, path, 40)
	layeredSound(t, root, "quiet-pattern", 250, stereoTone(750, 140, 90))
	commitIntake(t, root, programScript+`program.place(project.sound("quiet-pattern").audio.repeat(48), id="texture", at_ms=45000)`,
		"Add an unobtrusive loop within the program")
	before := deliveryProjectFiles(t, root)
	var checked deliverySummary
	var ref string
	for _, work := range []struct {
		verb, state string
	}{{"check", "cold"}, {"render", "cold"}, {"check", "warm"}, {"render", "warm"}} {
		t.Run(work.verb+"/"+work.state, func(t *testing.T) {
			run := runLongDelivery(t, root, work.verb, "program")
			report := readDeliverySummary(t, run.result)
			if report.Frames != 3600*48_000 || report.DurationMS != 3_600_000 || len(report.Scenes) != 40 ||
				report.Peak == nil || *report.Peak <= 0 {
				t.Fatalf("expected one hour of audio with 40 scenes, got %d frames, %d ms and %d scenes", report.Frames, report.DurationMS, len(report.Scenes))
			}
			for i, chapter := range report.Scenes {
				want := fmt.Sprintf("scene:%02d", i+7)
				if chapter.Scene != want || chapter.StartFrame != i*90*48_000 || chapter.EndFrame != (i+1)*90*48_000 {
					t.Errorf("chapter %d needs its 90-second range, got %+v", i+1, chapter)
				}
			}
			assertDeliveryMemory(t, work.verb+"/"+work.state, run)
			if work.verb == "render" {
				ref = programRenderRef(t, run.result)
			}
			if work.verb == "check" && work.state == "cold" {
				checked = report
				// Render cold too, including its source decoding.
				for path := range deliveryProjectFiles(t, root) {
					if !before[path] {
						requireOK(t, os.Remove(path))
					}
				}
			} else if !reflect.DeepEqual(report, checked) {
				t.Error("hour-long delivery should agree with the cold check")
			}
			if work.state == "warm" {
				assertDeliveryReuse(t, run.result)
			}
		})
	}
	t.Run("cold verification of the saved render", func(t *testing.T) {
		if ref == "" {
			t.Fatal("hour-long render did not produce a retained reference")
		}
		run := runLongDelivery(t, root, "check", ref, "--cold")
		assertDeliveryMemory(t, "cold verification", run)
		assertColdDeliveryDigest(t, run.result, checked.Digest)
	})
}

func assertDeliveryMemory(t *testing.T, task string, run longDeliveryResult) {
	t.Helper()
	const limit = 512 * 1024 * 1024
	t.Logf("%s took %s and used %.1f MiB peak RSS", task, run.ended.Sub(run.started).Round(time.Millisecond), float64(run.peakRSS)/(1024*1024))
	if run.peakRSS <= 0 || run.peakRSS > limit {
		t.Errorf("%s peak RSS %d bytes exceeds the %d-byte budget", task, run.peakRSS, limit)
	}
}
