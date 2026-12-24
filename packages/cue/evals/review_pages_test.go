package evals_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const reviewRate = 16000

func Test_CUE_034_ReviewPagesOverlapAndPlayThroughTheLastFrame(t *testing.T) {
	f := newReviewFixture(t, 43*reviewRate+1)
	args := []string{"--project", f.root, "review", f.take.Ref}
	var start, end int
	labels := make(map[string]bool)
	for number := 1; end < f.take.Frames; number++ {
		page := readReviewPage(t, f.current, f.take, f.reopen(t, args...))
		if page.Page != number || page.EndFrame <= end || page.EndFrame > f.take.Frames ||
			(number == 1 && page.StartFrame != 0) ||
			(number > 1 && (page.StartFrame <= start || page.StartFrame >= end)) {
			t.Fatalf("page %d covers [%d, %d) after [%d, %d), expected ordered overlap through frame %d (returned page %d)",
				number, page.StartFrame, page.EndFrame, start, end, f.take.Frames, page.Page)
		}
		if labels[page.Label] {
			t.Errorf("page label %q was repeated", page.Label)
		}
		labels[page.Label] = true
		if number == 1 && !slices.Contains(page.CueIDs, "chime") {
			t.Errorf("opening page must identify the timed cue at the opening, got %v", page.CueIDs)
		}
		f.play(t, page)
		if page.EndFrame == f.take.Frames {
			if !slices.Contains(page.CueIDs, "whistle") {
				t.Errorf("final page must identify the timed cue at the ending, got %v", page.CueIDs)
			}
			if len(page.NextArgs) != 0 {
				t.Errorf("last page offered a further page: %q", page.NextArgs)
			}
		} else if !slices.Contains(page.NextArgs, "review") || !slices.Contains(page.NextArgs, f.take.Ref) {
			t.Fatalf("page %d needs a runnable next page for %s, got %q", number, f.take.Ref, page.NextArgs)
		}
		args, start, end = page.NextArgs, page.StartFrame, page.EndFrame
	}
	if len(labels) < 2 {
		t.Fatal("the long recording fit in one page, so review supplied no overlap")
	}
	before := snapshotTree(t, f.root)
	for _, number := range []string{"0", strconv.Itoa(len(labels) + 1)} {
		assertInterviewRejection(t, f.run(t, "review", f.take.Ref, "--page", number))
	}
	assertTree(t, f.root, before)
}

func Test_CUE_034_ReviewReusesAndRepairsPreparedAudio(t *testing.T) {
	f := newReviewFixture(t, 43*reviewRate+1)
	beforeReview := []map[string]treeEntry{snapshotTree(t, f.root), snapshotTree(t, f.offline.cache)}
	args := []string{"--project", f.root, "review", f.take.Ref, "--page", "2"}
	first := readReviewPage(t, f.current, f.take, f.reopen(t, args...))
	wav := f.play(t, first)
	cache := findReviewPageFile(t, f, beforeReview, wav)
	before, err := os.Stat(cache)
	requireOK(t, err)
	reopened := readReviewPage(t, f.current, f.take, f.reopen(t, args...))
	assertReviewPageInterval(t, reopened, first)
	after, err := os.Stat(cache)
	requireOK(t, err)
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Errorf("reopening rewrote the verified page audio %q", cache)
	}
	if !bytes.Equal(f.play(t, reopened), wav) {
		t.Error("the reopened page played different audio")
	}

	// Detect changed bytes even when file size and mtime are identical.
	damaged, err := os.ReadFile(cache)
	requireOK(t, err)
	if bytes.Equal(damaged, wav) {
		damaged[len(damaged)-1] ^= 0x7f
	} else {
		damaged[0] ^= 0x7f
	}
	mode := after.Mode().Perm()
	requireOK(t, os.Chmod(cache, mode|0o200))
	requireOK(t, os.WriteFile(cache, damaged, mode))
	requireOK(t, os.Chmod(cache, mode))
	requireOK(t, os.Chtimes(cache, after.ModTime(), after.ModTime()))
	recovered := readReviewPage(t, f.current, f.take, f.reopen(t, args...))
	assertReviewPageInterval(t, recovered, first)
	if !bytes.Equal(f.play(t, recovered), wav) {
		t.Error("reopening the damaged page failed to recover its original playback")
	}
	storedRecording(t, f.root, f.original)
}

func Test_CUE_034_ReviewHelpBypassesBrokenProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	help := runCommand(t, "help", "review")
	assertEquivalentWorkflowResults(t, help, runCommand(t, "review", "--help"))
	for _, pattern := range []string{
		`\breview\s+<?REF>?\s+\[--page\s+<?N>?`,
		`\breview\s+<?REF>?\s+--heard\s+<?START_MS>?\s+<?END_MS>?\s+--sha\s+<?HASH>?\s+--note\s+<?TEXT\b`,
	} {
		assertWorkflowGuidance(t, runCommand(t, "help").body, pattern)
		assertWorkflowGuidance(t, help.body, pattern)
	}
	assertWorkflowGuidance(t, runCommand(t, "help", "history").body, `\bhistory\s+(?:<?REF\b|take:ID\b)`)
	assertTree(t, root, before)
}

func Test_CUE_035_OnlyExplicitValidHeardReportsSurviveReopen(t *testing.T) {
	f := newReviewFixture(t, 43*reviewRate+1)
	input := writeRecordingWAV(t, t.TempDir(), "different.wav", -2579)
	var other recordingView
	f.current, other = importRecording(t, f.current, input, "01", "performance", "alternate")
	history := func() []reviewObservation {
		return readReviewObservations(t, f.current, f.reopen(t, "--project", f.root, "history", f.take.Ref))
	}
	if got := history(); len(got) != 0 {
		t.Fatalf("new take already has observations: %+v", got)
	}
	page := readReviewPage(t, f.current, f.take, f.run(t, "review", f.take.Ref))
	// A failed retrieval and a later successful playback are both independent
	// of the listener reporting anything.
	occupied := filepath.Join(t.TempDir(), "occupied.wav")
	writeStory(t, occupied, "keep this")
	args := fillWorkflowArgs(t, page.ListenArgs, occupied)
	assertPlaybackFailure(t, f.reopen(t, args...), "AUDIO_OUTPUT_EXISTS")
	assertExchangeFile(t, occupied, "keep this")
	f.play(t, page)
	if got := history(); len(got) != 0 {
		t.Errorf("fetch and playback added observations: %+v", got)
	}
	assertReviewUnapproved(t, f.run(t, "show", f.take.Ref))

	const note = "The chime masks the first consonant. Expected a clear entrance."
	assertProjectResult(t, f.run(t, heardReviewArgs(f.take.Ref, f.take.Digest, note, 7, 250)...), f.current)
	obs := history()
	if len(obs) != 1 {
		t.Fatalf("expected one persisted observation, got %+v", obs)
	}
	if obs[0].Ref != f.take.Ref || obs[0].Digest != f.take.Digest || obs[0].Stage != "raw" ||
		obs[0].StartMS != 7 || obs[0].EndMS != 250 || strings.TrimSpace(obs[0].Actor) == "" || obs[0].Note != note {
		t.Errorf("observation must retain the take, source hash, stage, interval, actor and exact note: %+v", obs[0])
	}
	for _, tc := range []struct {
		name, digest, note string
		start, end         int
	}{
		{"stale digest", other.Digest, note, 7, 250},
		{"blank evidence", f.take.Digest, " \n\t", 7, 250},
		{"negative start", f.take.Digest, note, -1, 250},
		{"empty span", f.take.Digest, note, 7, 7},
		{"reversed span", f.take.Digest, note, 250, 7},
		{"past end", f.take.Digest, note, 7, f.take.DurationMS + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := f.run(t, heardReviewArgs(f.take.Ref, tc.digest, tc.note, tc.start, tc.end)...)
			assertInterviewRejection(t, result)
			if got := history(); !reflect.DeepEqual(got, obs) {
				t.Errorf("rejected report changed history: %+v", got)
			}
		})
	}

	const laterNote = "Both voices remain distinct in the next passage."
	assertProjectResult(t, f.run(t, heardReviewArgs(f.take.Ref, f.take.Digest, laterNote, 192, 960)...), f.current)
	wantSecond := reviewObservation{f.take.Ref, f.take.Digest, "raw", 192, 960, obs[0].Actor, laterNote}
	obs = append(obs, wantSecond)
	if got := history(); !slices.Equal(got, obs) {
		t.Errorf("history must keep both overlapping reports in order: got %+v, want %+v", got, obs)
	}

	beforeEdit := showInterviewBrief(t, f.current).BriefRevision
	file := filepath.Join(t.TempDir(), "revised.md")
	writeStory(t, file, "# Revised brief\n\nLeave room after the chime.\n")
	edit := f.run(t, "import", "document", file, "--id", "brief", "--base", f.current.Revision)
	f.current = assertSceneWrite(t, f.current, edit)
	if got := history(); !reflect.DeepEqual(got, obs) {
		t.Errorf("a brief edit changed the take's observations: %+v", got)
	}
	briefHistory := f.run(t, "history", "brief")
	assertProjectResult(t, briefHistory, f.current)
	var log struct {
		History []struct {
			OldRevision string `json:"old_revision"`
			NewRevision string `json:"new_revision"`
		}
		Observations []reviewObservation
	}
	requireOK(t, json.Unmarshal(briefHistory.body, &log))
	newBrief := showInterviewBrief(t, f.current).BriefRevision
	if len(log.History) != 1 || log.History[0].OldRevision != beforeEdit || log.History[0].NewRevision != newBrief ||
		len(log.Observations) != 0 || bytes.Contains(briefHistory.body, []byte(note)) {
		t.Errorf("brief history must recover its edit separately from listening evidence: %s", briefHistory.body)
	}
	assertReviewUnapproved(t, f.run(t, "show", f.take.Ref))
	assertRecordingCheck(t, f.current, "01", currentRecording("performance", f.take))
}

func Test_CUE_036_StatusMergesReportsAndNextResumesAtTheFirstGap(t *testing.T) {
	f := newReviewFixture(t, 43*reviewRate+1)
	input := writeRecordingWAV(t, t.TempDir(), "alternate.wav", 876)
	var alternate recordingView
	f.current, alternate = importRecording(t, f.current, input, "01", "performance", "alternate")
	status := func(state string, covered int) {
		t.Helper()
		scene := f.reopen(t, "--project", f.root, "status", "01")
		assertProjectResult(t, scene, f.current)
		assertReviewCoverageFields(t, scene.body, f.take, state, covered)
		project := f.reopen(t, "--project", f.root, "status")
		var catalog struct{ Scenes []json.RawMessage }
		requireOK(t, json.Unmarshal(project.body, &catalog))
		assertProjectResult(t, project, f.current)
		if len(catalog.Scenes) != 1 {
			t.Fatalf("expected one scene summary, got %s", project.body)
		}
		assertReviewCoverageFields(t, catalog.Scenes[0], f.take, state, covered)
	}
	report := func(take recordingView, start, end int) {
		t.Helper()
		const note = "Checked the signal at the reported times."
		assertProjectResult(t, f.run(t, heardReviewArgs(take.Ref, take.Digest, note, start, end)...), f.current)
	}

	status("unknown", 0)
	assertRecordingCheck(t, f.current, "01", currentRecording("performance", f.take))
	report(alternate, 0, alternate.DurationMS)
	status("unknown", 0)
	report(f.take, 29000, 33000)
	status("partial", 4*reviewRate)
	report(f.take, 0, 22000)
	report(f.take, 21000, 25200)
	status("partial", 29200*reviewRate/1000)
	f.current, _ = answerInterview(t, f.current, "title", "A new working title")
	status("partial", 29200*reviewRate/1000)
	f.assertResume(t, 25200*reviewRate/1000, 29000*reviewRate/1000)
	report(f.take, 25200, 29000)
	status("partial", 33*reviewRate)
	f.assertResume(t, 33*reviewRate, f.take.Frames)
	report(f.take, 33000, f.take.DurationMS)
	status("complete", f.take.Frames)
	assertReviewUnapproved(t, f.run(t, "show", f.take.Ref))
}

func Test_CUE_036_HeardCoverageKeepsTheTakeAndStageIdentity(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	input := filepath.Join(t.TempDir(), "copy.wav")
	requireOK(t, os.WriteFile(input, f.original, 0o644))
	var alternate recordingView
	f.current, alternate = importRecording(t, f.current, input, "01", "performance", "same-audio")
	if alternate.Digest != f.take.Digest || alternate.Ref == f.take.Ref {
		t.Fatalf("fixture needs distinct takes with identical source bytes, got %+v and %+v", f.take, alternate)
	}

	const note = "The full reading is clear."
	assertProjectResult(t, f.run(t, heardReviewArgs(alternate.Ref, alternate.Digest, note, 0, alternate.DurationMS)...), f.current)
	editRef := "edit:" + strings.TrimPrefix(f.take.Ref, "take:")
	explicit := []string{"--project", f.root}
	// The raw take ID and digest cannot address an unregistered edited stage.
	assertInterviewRejection(t, f.reopen(t, append(explicit, "review", editRef)...))
	assertInterviewRejection(t, f.reopen(t, append(explicit, heardReviewArgs(editRef, f.take.Digest, note, 0, f.take.DurationMS)...)...))
	if got := readReviewObservations(t, f.current, f.reopen(t, append(explicit, "history", f.take.Ref)...)); len(got) != 0 {
		t.Errorf("a report for another identity added observations to %s: %+v", f.take.Ref, got)
	}
	status := f.reopen(t, append(explicit, "status", "01")...)
	assertProjectResult(t, status, f.current)
	assertReviewCoverageFields(t, status.body, f.take, "unknown", 0)
	var scene struct {
		Review []struct{ Ref, Stage string }
	}
	requireOK(t, json.Unmarshal(status.body, &scene))
	if len(scene.Review) != 1 || scene.Review[0].Ref != f.take.Ref || scene.Review[0].Stage != "raw" {
		t.Errorf("status must report only the selected raw take in this scene, got %+v", scene.Review)
	}
}

func Test_CUE_036_RegisteredEditAndRawTakeKeepIndependentCoverage(t *testing.T) {
	help := runRecordingCommand(t, "help", "review")
	if help.status != 0 && help.Error.Code != "USAGE" {
		t.Fatalf("cue help review failed: %s", help.body)
	}
	if help.status != 0 || !hasGuidance(help.body, regexp.MustCompile(`\bedit:`)) {
		t.Skip("cue review does not yet advertise edited recordings")
	}

	f := newReviewFixture(t, reviewRate+1)
	call := func(args ...string) commandResult {
		t.Helper()
		return f.reopen(t, append([]string{"--project", f.root}, args...)...)
	}
	const rawNote = "Heard the first half of the original reading."
	assertProjectResult(t, call(heardReviewArgs(f.take.Ref, f.take.Digest, rawNote, 0, 500)...), f.current)
	const rawCovered = reviewRate / 2
	statusWithRawCoverage := func() commandResult {
		t.Helper()
		status := call("status", "01")
		assertProjectResult(t, status, f.current)
		assertReviewCoverageFields(t, status.body, f.take, "partial", rawCovered)
		return status
	}
	statusWithRawCoverage()

	script := filepath.Join(t.TempDir(), "trim.star")
	writeStory(t, script, `scene = project.scene("01")
scene.set_edit(scene.edit.audio.clip(200, 800))
`)
	f.current = assertSceneWrite(t, f.current, call("run", "--apply", "--key", "trim-reading", "--reason", "Keep the middle of the reading.", script))

	status := statusWithRawCoverage()
	var scene struct{ Review []reviewCoverage }
	requireOK(t, json.Unmarshal(status.body, &scene))
	editIndex := slices.IndexFunc(scene.Review, func(entry reviewCoverage) bool {
		return strings.HasPrefix(entry.Ref, "edit:")
	})
	if editIndex < 0 {
		t.Fatalf("status must expose the committed edit alongside its raw take: %s", status.body)
	}
	edit := scene.Review[editIndex]
	const editDurationMS = 600
	const editRate = 48000
	const editFrames = editDurationMS * editRate / 1000
	if edit.Stage == "" || edit.Stage == "raw" || edit.Digest == "" || edit.Digest == f.take.Digest ||
		edit.Status != "unknown" || edit.CoveredFrames == nil || *edit.CoveredFrames != 0 || edit.TotalFrames != editFrames {
		t.Fatalf("the new edit must start with zero heard frames in its own clock: %s", status.body)
	}
	pageResult := call("review", edit.Ref)
	assertProjectResult(t, pageResult, f.current)
	var page reviewPage
	page.StartFrame = -1
	requireOK(t, json.Unmarshal(pageResult.body, &page))
	if page.Ref != edit.Ref || page.Stage != edit.Stage || page.Scene != f.take.Scene ||
		page.Digest != edit.Digest || page.SourceSampleRate != editRate ||
		page.StartFrame != 0 || page.EndFrame <= 0 || page.EndFrame > editFrames {
		t.Errorf("review must open the committed edit in its own clock: %s", pageResult.body)
	}

	const editNote = "Heard the entire trimmed reading."
	assertProjectResult(t, call(heardReviewArgs(edit.Ref, edit.Digest, editNote, 0, editDurationMS)...), f.current)
	status = statusWithRawCoverage()
	scene.Review = nil
	requireOK(t, json.Unmarshal(status.body, &scene))
	if !slices.ContainsFunc(scene.Review, func(entry reviewCoverage) bool {
		return entry.Ref == edit.Ref && entry.Stage == edit.Stage && entry.Digest == edit.Digest &&
			entry.Status == "complete" && entry.CoveredFrames != nil && *entry.CoveredFrames == editFrames && entry.TotalFrames == editFrames
	}) {
		t.Errorf("an edited heard report must complete only the edited timeline: %s", status.body)
	}
	obs := readReviewObservations(t, f.current, call("history", f.take.Ref))
	if len(obs) != 1 || obs[0].Ref != f.take.Ref || obs[0].Digest != f.take.Digest ||
		obs[0].Stage != "raw" || obs[0].StartMS != 0 || obs[0].EndMS != 500 || obs[0].Note != rawNote {
		t.Errorf("edited review must preserve the original raw observation: %+v", obs)
	}
}

func Test_CUE_037_FirstReviewPageGuidesRemediesUnderTheLivePolicy(t *testing.T) {
	f := newReviewFixture(t, reviewRate+1)
	const decisionReason = "The producer changed how remedies are chosen."
	for _, tc := range []struct {
		mode      string
		authority []string
	}{
		{"delegated", []string{`(?i)\b(agent|director|you)\b[^.!?]*\b(reversib\w*|local)\b`, `(?i)\b(consult\w*|ask|check with)\b[^.!?]*\bproducer\b`, `(?i)\b(significant|major)\b`, `(?i)\b(spend\w*|funds?|budget)\b`}},
		{"consultative", []string{`(?i)\bproducer\b[^.!?]*\b(choos\w*|decid\w*|choice|decision|select\w*)\b`}},
		{"autonomous", []string{`(?i)\b(agent|director|you)\b[^.!?]*\b(choos\w*|decid\w*|act\w*|choice)\b`, `(?i)\bbrief\b`, `(?i)\b(exist\w*|separat\w*|independent|prior)\b[^.!?]*\b(grant\w*|authoriz\w*|permission)\b`}},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			if tc.mode != "delegated" {
				f.current, _ = answerInterview(t, f.current, "editorial_policy", tc.mode, "--reason", decisionReason)
			}
			result := f.reopen(t, "--project", f.root, "review", f.take.Ref)
			page := readReviewPage(t, f.current, f.take, result)
			if page.Page != 1 || page.Policy != tc.mode {
				t.Errorf("opening review must identify the current policy %q, got page %d and %q", tc.mode, page.Page, page.Policy)
			}
			for _, pattern := range tc.authority {
				if !regexp.MustCompile(pattern).MatchString(page.Authority) {
					t.Errorf("authority for %s must explain %q, got %q", tc.mode, pattern, page.Authority)
				}
			}
			for _, pattern := range []string{
				`\bscene\b`, `\b(time\w*|range|interval)\b`, `\bevidence\b`,
				`\b(expect\w*|intended)\b`, `\b(observ\w*|heard)\b`,
				`\b(compar\w*|consider\w*|weigh\w*)\b`, `\b(edit\w*|local fix)\b`, `\b(regenerat\w*|re[- ]?record\w*)\b`,
				`\b(revis\w*|new|adjust\w*|chang\w*)\s+direction\b`, `\baccept\w*\b`,
				`\bquality\b`, `\bcost\b`, `\bcontinuity\b`,
				`\b(risk\w*|los\w*)\b[^.!?]*\bperformance\b|\bperformance\b[^.!?]*\b(risk\w*|los\w*)\b`,
				`\b(record|log|write down)\b[^.!?]*\b(choice|decision|remedy)\b[^.!?]*\bbefore\b[^.!?]*\b(act\w*|appl\w*|chang\w*|correct\w*|fix\w*)\b`,
				`\b(no approval|not (?:an? )?approval|approval (?:is|requires|must|remains) separate|approval requires a separate)\b|\b(playback|listening)\b[^.!?]*\b(does not|never|cannot|can't)\b[^.!?]*\bapprov\w*\b`,
			} {
				if !regexp.MustCompile("(?i)" + pattern).MatchString(page.Guidance) {
					t.Errorf("first-page guidance must cover %q, got %q", pattern, page.Guidance)
				}
			}
		})
	}
}

type reviewFixture struct {
	root, caller string
	current      projectIdentity
	take         recordingView
	offline      playbackFixture
	original     []byte
	pcm          []int16
}

func newReviewFixture(t *testing.T, frames int) reviewFixture {
	t.Helper()
	root, current, source := sceneBookProject(t, "integrated-scene@1")
	scene := readyScene(source)
	zero := 0
	scene.Cues[0].StartMS = &zero
	if frames > 43*reviewRate {
		ending := 42900
		scene.Cues = append(scene.Cues, sceneCue{
			ID: "whistle", Kind: "sfx", Description: "The departing ferry", DurationMS: 200, StartMS: &ending,
		})
	}
	current = writeBookScene(t, current, "01", scene)
	pcm := make([]int16, frames)
	for i := range pcm {
		pcm[i] = int16(i%251 - 125)
	}
	pcm[len(pcm)-1] = -12345
	format, data := pcm16Chunks(reviewRate, 1, pcm)
	original := riffWAV(wavChunk{"JUNK", []byte("review source")}, format, data)
	path := filepath.Join(t.TempDir(), "rehearsal.wav")
	requireOK(t, os.WriteFile(path, original, 0o644))
	current, take := importRecording(t, current, path, "01", "performance", "rehearsal")
	requireOK(t, os.Remove(path))
	caller := t.TempDir()
	requireOK(t, os.MkdirAll(filepath.Join(caller, ".cue"), 0o755))
	writeStory(t, filepath.Join(caller, projectMarker), "{broken")
	offline := playbackFixture{cache: t.TempDir(), now: time.UnixMilli(1900000000000)}
	return reviewFixture{root: root, caller: caller, current: current, take: take, offline: offline, original: original, pcm: pcm}
}

func (f reviewFixture) run(t *testing.T, args ...string) commandResult {
	t.Helper()
	return f.offline.run(t, f.offline.now, args...)
}

func (f reviewFixture) reopen(t *testing.T, args ...string) commandResult {
	t.Helper()
	return f.offline.reopen(t, f.caller, f.offline.now, args...)
}

type reviewPage struct {
	listenView
	Ref        string   `json:"ref"`
	Stage      string   `json:"stage"`
	Scene      string   `json:"scene"`
	Page       int      `json:"page"`
	CueIDs     []string `json:"cue_ids"`
	ListenArgs []string `json:"listen_args"`
	Policy     string   `json:"policy"`
	Authority  string   `json:"authority"`
	Guidance   string   `json:"guidance"`
}

func readReviewPage(t *testing.T, current projectIdentity, take recordingView, result commandResult) reviewPage {
	t.Helper()
	assertProjectResult(t, result, current)
	if result.status != 0 {
		t.FailNow()
	}
	var page reviewPage
	page.StartFrame = -1
	requireOK(t, json.Unmarshal(result.body, &page))
	if page.Ref != take.Ref || page.Scene != take.Scene || page.Stage != "raw" ||
		page.Digest != take.Digest || page.SourceSampleRate != take.SampleRate || strings.TrimSpace(page.Label) == "" ||
		page.StartFrame < 0 || page.EndFrame <= page.StartFrame || page.EndFrame > take.Frames ||
		page.DurationMS != ((page.EndFrame-page.StartFrame)*1000+take.SampleRate-1)/take.SampleRate {
		t.Fatalf("review must label the exact source, stage and frame interval: %+v", page)
	}
	if page.AudioURL != "" || len(page.ListenArgs) < 4 || page.ListenArgs[0] != "listen" ||
		!strings.HasPrefix(page.ListenArgs[1], "audio:") || !slices.Contains(page.ListenArgs, "--out") {
		t.Fatalf("review must offer playback through a listening handle, got %q", page.ListenArgs)
	}
	return page
}

func assertReviewPageInterval(t *testing.T, got, want reviewPage) {
	t.Helper()
	if got.Page != want.Page || got.StartFrame != want.StartFrame || got.EndFrame != want.EndFrame {
		t.Errorf("page %d reopened with different coordinates [%d, %d), want [%d, %d)",
			want.Page, got.StartFrame, got.EndFrame, want.StartFrame, want.EndFrame)
	}
}

func (f reviewFixture) play(t *testing.T, page reviewPage) []byte {
	t.Helper()
	output := filepath.Join(t.TempDir(), "page.wav")
	args := fillWorkflowArgs(t, page.ListenArgs, output)
	result := f.reopen(t, args...)
	assertListenInterval(t, result, f.take.Digest, f.take.SampleRate, page.StartFrame, page.EndFrame)
	wav, err := os.ReadFile(output)
	requireOK(t, err)
	rate, channels, pcm := readListenWAV(t, wav)
	if rate != reviewRate || channels != 1 || !slices.Equal(pcm, f.pcm[page.StartFrame:page.EndFrame]) {
		t.Fatalf("playback must match the source samples in [%d, %d), got %d Hz and %d samples with %d channels",
			page.StartFrame, page.EndFrame, rate, len(pcm), channels)
	}
	return wav
}

// Find a newly persisted cache artifact for fault injection. Favor a direct
// WAV match so damaging the PCM can leave a structurally valid clip.
func findReviewPageFile(t *testing.T, f reviewFixture, before []map[string]treeEntry, wav []byte) string {
	t.Helper()
	var candidate string
	var size int
	for i, root := range []string{f.root, f.offline.cache} {
		var wavPath string
		requireOK(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || !entry.Type().IsRegular() {
				return err
			}
			if _, existed := before[i][path]; existed {
				return nil
			}
			body, err := os.ReadFile(path)
			if bytes.Equal(body, wav) {
				wavPath = path
				return fs.SkipAll
			}
			// Handle receipts contain expiry metadata and can be issued anew.
			var receipt struct {
				ExpiresAt int64 `json:"expires_at"`
			}
			if len(body) > size && (json.Unmarshal(body, &receipt) != nil || receipt.ExpiresAt == 0) {
				candidate, size = path, len(body)
			}
			return err
		}))
		if wavPath != "" {
			return wavPath
		}
	}
	if candidate == "" {
		t.Fatal("review did not persist a disposable page artifact")
	}
	return candidate
}

type reviewObservation struct {
	Ref     string `json:"ref"`
	Digest  string `json:"digest"`
	Stage   string `json:"stage"`
	StartMS int    `json:"start_ms"`
	EndMS   int    `json:"end_ms"`
	Actor   string `json:"actor"`
	Note    string `json:"note"`
}

func readReviewObservations(t *testing.T, current projectIdentity, result commandResult) []reviewObservation {
	t.Helper()
	assertProjectResult(t, result, current)
	if result.status != 0 {
		t.FailNow()
	}
	var history struct{ Observations *[]reviewObservation }
	requireOK(t, json.Unmarshal(result.body, &history))
	if history.Observations == nil {
		t.Fatalf("take history must report a separate observations array, got %s", result.body)
	}
	assertReviewUnapproved(t, result)
	return *history.Observations
}

func heardReviewArgs(ref, digest, note string, start, end int) []string {
	return []string{"review", ref, "--heard", strconv.Itoa(start), strconv.Itoa(end), "--sha", digest, "--note", note}
}

func assertReviewUnapproved(t *testing.T, result commandResult) {
	t.Helper()
	if regexp.MustCompile(`"(?:approval|approved)"\s*:\s*true|:\s*"(?:approve|approved)"\s*[,}]`).Match(result.body) {
		t.Errorf("review cannot approve the take: %s", result.body)
	}
}

type reviewFrames struct {
	StartFrame int `json:"start_frame"`
	EndFrame   int `json:"end_frame"`
}

type reviewCoverage struct {
	Ref           string `json:"ref"`
	Stage         string `json:"stage"`
	Digest        string `json:"digest"`
	Status        string `json:"status"`
	CoveredFrames *int   `json:"covered_frames"`
	TotalFrames   int    `json:"total_frames"`
}

func assertReviewCoverageFields(t *testing.T, body []byte, take recordingView, state string, covered int) {
	t.Helper()
	if bytes.Contains(body, []byte("Checked the signal at the reported times.")) {
		t.Error("status disclosed the full observation note")
	}
	var view struct {
		Review []reviewCoverage `json:"review"`
	}
	requireOK(t, json.Unmarshal(body, &view))
	for _, entry := range view.Review {
		if entry.Ref != take.Ref || entry.Stage != "raw" {
			continue
		}
		if entry.Digest != take.Digest || entry.Status != state || entry.CoveredFrames == nil ||
			*entry.CoveredFrames != covered || entry.TotalFrames != take.Frames {
			t.Errorf("want %s raw coverage %s with %d of %d frames, got %s", take.Ref, state, covered, take.Frames, body)
		}
		assertWorkflowGuidance(t, body, "^"+regexp.QuoteMeta(take.Scene)+"$")
		return
	}
	t.Fatalf("status must show coverage for %s at the raw stage, got %s", take.Ref, body)
}

func (f reviewFixture) assertResume(t *testing.T, start, end int) {
	t.Helper()
	result := f.reopen(t, "--project", f.root, "next")
	assertProjectResult(t, result, f.current)
	var next struct {
		Uncovered reviewFrames `json:"uncovered"`
		NextArgs  []string     `json:"next_args"`
	}
	requireOK(t, json.Unmarshal(result.body, &next))
	if next.Uncovered != (reviewFrames{StartFrame: start, EndFrame: end}) ||
		!slices.Contains(next.NextArgs, "review") || !slices.Contains(next.NextArgs, f.take.Ref) {
		t.Fatalf("next must target the earliest gap [%d, %d) of %s, got %s", start, end, f.take.Ref, result.body)
	}
	page := readReviewPage(t, f.current, f.take, f.reopen(t, next.NextArgs...))
	if page.StartFrame > start || page.EndFrame <= start {
		t.Errorf("next opened [%d, %d), which misses first uncovered frame %d", page.StartFrame, page.EndFrame, start)
	}
}
