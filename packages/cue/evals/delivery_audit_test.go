package evals_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type auditMaster struct {
	programArtifact
	Frames int    `json:"frames"`
	Status string `json:"status"`
}

type auditTake struct {
	recordingView
	RequestStatus string `json:"request_status"`
	RequestDigest string `json:"request_digest"`
	RequestTake   string `json:"request_take"`
}

type auditChapter struct {
	programChapter
	ArtifactDigest string      `json:"artifact_digest"`
	SelectedTakes  []auditTake `json:"selected_takes"`
}

type auditReview struct {
	reviewCoverage
	Heard     []reviewFrames `json:"heard"`
	Uncovered []reviewFrames `json:"uncovered"`
}

type auditApproval struct {
	approvalStatus
	Decision *decisionEvent `json:"decision"`
}

type auditIssue struct {
	editorialIssue
	Verification *issueVerification `json:"verification"`
}

type auditFinding struct {
	Code     string   `json:"code"`
	Target   string   `json:"target"`
	Hint     string   `json:"hint"`
	NextArgs []string `json:"next_args"`
}

type deliveryAudit struct {
	Master     auditMaster     `json:"master"`
	Chapters   []auditChapter  `json:"chapters"`
	Review     []auditReview   `json:"review"`
	Approvals  []auditApproval `json:"approvals"`
	Repairs    []auditIssue    `json:"repairs"`
	OpenIssues []auditIssue    `json:"open_issues"`
	Findings   []auditFinding  `json:"findings"`
	Billing    struct {
		Budget json.RawMessage `json:"budget"`
		Jobs   []struct {
			settlementJob
			BillingState string `json:"billing_state"`
		} `json:"jobs"`
	} `json:"billing"`
	Cold *struct {
		auditMaster
		Chapters []auditChapter `json:"chapters"`
	} `json:"cold"`
}

type auditProduction struct {
	stagePerformanceFixture
	caller string
	source string
}

func newAuditProduction(t *testing.T, strategy string) *auditProduction {
	t.Helper()
	story, err := filepath.Abs("../../../testdata/radio/source.txt")
	requireOK(t, err)
	storyBytes, err := os.ReadFile(story)
	requireOK(t, err)
	root := filepath.Join(t.TempDir(), "point-orra")
	f := &auditProduction{
		stagePerformanceFixture: stagePerformanceFixture{immutableClipFixture: immutableClipFixture{
			root: root, current: initProject(t, root), playbackFixture: newClipPlayback(t),
		}},
		caller: t.TempDir(),
	}
	imported := f.write(t, "import", "source", story, "--id", "point-orra")
	f.source = editorialField[string](t, imported.body, "ref")
	source := f.read(t, "show", f.source)
	if editorialField[string](t, source.body, "digest") != voiceSampleDigest(storyBytes) ||
		editorialField[string](t, source.body, "text") != string(storyBytes) {
		t.Fatalf("source did not reopen with the original bytes: %s", source.body)
	}
	f.write(t, "answer", "title", "Point Orra", "audience", "Radio drama listeners",
		"treatment", "Keep the rising call and its echo", "narrator", "Lina on the midnight watch",
		"sound", "A relay signal heard from two rooms", "strategy", strategy)
	f.write(t, "setup")
	f.write(t, "import", "voice", sceneInput(t, map[string]string{
		"name": "Lina", "direction": "Measured and close", "fish_id": "fixture-lina",
	}), "--id", "lina")
	return f
}

func (f *auditProduction) reopen(t *testing.T, args ...string) commandResult {
	t.Helper()
	if !slices.Contains(args, "--project") {
		args = append([]string{"--project", f.root}, args...)
	}
	return f.playbackFixture.reopen(t, f.caller, f.now, args...)
}

func (f *auditProduction) read(t *testing.T, args ...string) commandResult {
	t.Helper()
	result := f.reopen(t, args...)
	assertLedgerSuccess(t, result, f.current)
	return result
}

func (f *auditProduction) write(t *testing.T, args ...string) commandResult {
	t.Helper()
	result := f.reopen(t, args...)
	f.current = assertSceneWrite(t, f.current, result)
	return result
}

func (f *auditProduction) addScene(t *testing.T, id, title, location, text string, layered bool) sceneDocument {
	t.Helper()
	doc := sceneDocument{Title: title, Source: f.source, Beat: "Lina listens for the return call", Location: location,
		Cues:  []sceneCue{{ID: "opening", Kind: "dialogue", Voice: "lina", Text: text}},
		Turns: []sceneTurn{{Cue: "opening", Delivery: "With a held breath"}},
	}
	if layered {
		doc.Cues = append(doc.Cues, sceneCue{ID: "relay", Kind: "sfx", Description: "Two dry relay notes", DurationMS: 800})
	}
	f.write(t, "import", "scene", sceneInput(t, doc), "--id", id)
	return doc
}

func (f *auditProduction) takeIn(t *testing.T, scene, id string, wav []byte) recordingView {
	t.Helper()
	path := filepath.Join(t.TempDir(), id+".wav")
	requireOK(t, os.WriteFile(path, wav, 0o600))
	result := f.write(t, "import", "take", path, "--scene", scene, "--job", "performance", "--id", id)
	requireOK(t, os.Remove(path))
	var take recordingView
	requireOK(t, json.Unmarshal(result.body, &take))
	if take.Origin != "imported" || take.Scene != "scene:"+scene || take.Digest != voiceSampleDigest(wav) {
		t.Fatalf("import did not retain selected take provenance: %s", result.body)
	}
	return take
}

func (f *auditProduction) approve(t *testing.T, takes ...recordingView) {
	t.Helper()
	call := func(args ...string) commandResult { return f.reopen(t, args...) }
	approveTarget(t, f.current, call, "voice:lina")
	var scenes []string
	for _, take := range takes {
		if !slices.Contains(scenes, take.Scene) {
			scenes = append(scenes, take.Scene)
			approveTarget(t, f.current, call, "script:"+strings.TrimPrefix(take.Scene, "scene:"))
		}
		approveTarget(t, f.current, call, take.Ref)
	}
	for _, scene := range scenes {
		approveTarget(t, f.current, call, scene)
	}
}

func (f *auditProduction) exportArtifact(t *testing.T, artifact programArtifact) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "export.wav")
	f.read(t, "export", artifact.Ref, path)
	wav, err := os.ReadFile(path)
	requireOK(t, err)
	if artifact.Digest != "" && voiceSampleDigest(wav) != artifact.Digest {
		t.Fatalf("export of %s does not match digest %s", artifact.Ref, artifact.Digest)
	}
	return wav
}

func (f *auditProduction) audit(t *testing.T, cold bool) commandResult {
	t.Helper()
	args := []string{"check", "program", "--audit"}
	if cold {
		args = append(args, "--cold")
	}
	return f.reopen(t, args...)
}

const pointOrraRepairs = `
scene = project.scene("01")
raw = scene.take("performance").audio
low = raw.clip(1200, 1600)
high = raw.clip(500, 900)
space = raw.clip(900, 1200)
choices = [
    ("Restore the call", audio.join([low, space, high])),
    ("Bring the notes closer", audio.join([low, audio.silence(150), high, audio.silence(150)])),
    ("Soften the reply", audio.join([low, space, high.gain(-6)])),
]
for label, replacement in choices:
    edit = raw.replace(500, 1600, replacement)
    option = scene.candidate(label=label, edit=edit, issue="reversed-signal")
    option.listen(400, 1700)
    option.propose()
`

func Test_CUE_211_ImportedPointOrraReopensWithExactRepairAndColdMaster(t *testing.T) {
	relay, err := os.ReadFile("../../../testdata/radio/relay.wav")
	requireOK(t, err)
	bed, err := os.ReadFile("../../../testdata/radio/bed.wav")
	requireOK(t, err)
	f := newAuditProduction(t, "integrated-scene@1")
	f.addScene(t, "01", "Midnight Watch", "Relay Room", "Are you still there?", false)
	f.addScene(t, "02", "The Reply", "Empty Stairwell", "The same two notes came back.", false)
	take := f.takeIn(t, "01", "descending-call", relay)
	reply := f.takeIn(t, "02", "stairwell-bed", bed)
	f.take = take
	_, _, original := readListenWAV(t, relay)
	f.pcm = original

	analysis := readSignalAnalysis(t, f.read(t, "analyze", take.Ref, "0", "1900"))
	assertAnalysisTones(t, analysis.Tones, []expectedAnalysisTone{
		{analysisSpan{500, 900}, 880}, {analysisSpan{1200, 1600}, 440},
	}, analysisSpan{0, 1900})

	low := f.write(t, "sound", "relay-low", take.Ref, "1200", "1600")
	high := f.write(t, "sound", "relay-high", take.Ref, "500", "900")
	signal := []string{editorialField[string](t, low.body, "digest"), editorialField[string](t, high.body, "digest")}
	f.commit(t, "point-orra-rooms", `
for note, start in [("low", 1700), ("high", 2400)]:
    sound = project.sound("relay-" + note).audio
    project.scene("01").place(sound, id="room-" + note, at_ms=start, anchor="timeline", gain_db=-9, pan=-0.5)
    project.scene("02").place(sound, id="stairwell-" + note, at_ms=start, anchor="timeline", gain_db=-12, pan=0.75,
        acoustics={"reflections": [{"delay_ms": 120, "gain_db": -8, "pan": -1}]})
program = project.program
edit = program.edit()
edit["gap_ms"] = 125
program.set_edit(edit)
`)
	room, stair := showPlacements(t, &f.stagePerformanceFixture, "01"), showPlacements(t, &f.stagePerformanceFixture, "02")
	for i, digest := range signal {
		start := (1700 + 700*i) * 48
		if len(room) != 2 || len(stair) != 2 || room[i].DryDigest != digest || stair[i].DryDigest != digest ||
			room[i].StartFrame != start || stair[i].StartFrame != start ||
			room[i].Pan != -0.5 || stair[i].Pan != 0.75 || stair[i].EndFrame-stair[i].DirectEndFrame != 120*48 {
			t.Fatalf("the same rising signal must have two distinct treatments: %+v, %+v", room, stair)
		}
	}

	beforeBudget := f.read(t, "budget")
	beforeJobs := f.read(t, "jobs")
	originalMaster := f.master(t)
	input := bellIssue(take)
	input.ID, input.analysisSpan = "reversed-signal", analysisSpan{500, 1600}
	input.Expected, input.Observed = "Low then high, as written", "The high note precedes the low note"
	input.Evidence = "The measured sustained tones are 880 Hz at 500 ms and 440 Hz at 1200 ms."
	input.Remedies = []issueRemedy{{"edit", "Reorder the two original notes"}, {"regenerate", "Record the call again"}, {"accept", "Keep the descending call"}}
	path := filepath.Join(t.TempDir(), "issue.json")
	writeIssueInput(t, path, input)
	intake := f.read(t, "issue", "01", path)
	filed := readEditorialIssue(t, f.current, intake)
	assertIssueRecord(t, readIssue(t, f.current, intake), input, take.Scene)
	f.read(t, filed.ListenArgs...)
	delegated := f.choose(t, filed, "edit", "agent", "delegated")
	old := f.saveRepairs(t, delegated)

	f.changePolicy(t, "consultative")
	consultative := f.issue(t, filed.ID)
	if consultative.Resolution != nil || !slices.Contains(consultative.PriorResolutions, *delegated.Resolution) {
		t.Fatalf("policy change must supersede the delegated decision: %+v", consultative)
	}
	rejectedState := f.read(t, "status", "01")
	assertFrozenApplyRejection(t, f.reopen(t, frozenApplyArgs(old[0].ID)...), `(?i)policy|stale|authorit`)
	assertEquivalentWorkflowResults(t, rejectedState, f.read(t, "status", "01"))
	if f.master(t).Digest != originalMaster.Digest {
		t.Fatal("applying an option saved under the superseded policy changed the original master")
	}
	f.assertOriginal(t)
	reason := "The producer chose the original two notes in rising order with their full spacing."
	producer := assertIssueResolution(t, f.current, f.reopen(t, issueDecisionArgs(consultative, "edit", "producer", reason)...),
		consultative, "edit", "producer", reason, "consultative")
	assertDecisions(t, f.current, f.read(t, "history"))
	options := f.saveRepairs(t, producer)
	chosen := options[0]
	if chosen.ID == old[0].ID || chosen.PreviewDigest != old[0].PreviewDigest {
		t.Fatalf("the refreshed comparison must retain the sound with a new authorized identity: %+v", chosen)
	}
	audition := f.exportProposal(t, chosen.ID)
	receipt := f.applyChoice(t, chosen)
	assertFrozenChoiceHistory(t, &f.stagePerformanceFixture, chosen, receipt)
	edit := f.currentEdit(t)
	edited := f.exportArtifact(t, programArtifact{Ref: f.master(t).Ref, Digest: edit.Digest})
	_, _, repaired := readListenWAV(t, edited)
	if len(repaired) != len(original) || !slices.Equal(repaired[:2*500*48], original[:2*500*48]) ||
		!slices.Equal(repaired[2*1600*48:], original[2*1600*48:]) {
		t.Fatal("the exact stereo samples outside the correction, including fractional EOF, must survive")
	}
	assertListenStereo(t, audition, repaired[2*400*48:2*1700*48])
	assertSampleTone(t, repaired, 550, 850, 440)
	assertSampleTone(t, repaired, 1250, 1550, 880)
	f.assertOriginal(t)
	assertDecisions(t, f.current, f.read(t, "history"))

	next := readOperationalNext(t, f.current, f.read(t, "next"))
	recheck := f.read(t, next.NextArgs...)
	var listened listenView
	requireOK(t, json.Unmarshal(recheck.body, &listened))
	if listened.Digest != edit.Digest || listened.StartFrame > 500*48 || listened.EndFrame < 1600*48 {
		t.Fatalf("fresh handoff must play the committed correction: %s", recheck.body)
	}
	evidence := "The committed samples cross zero at 440 Hz then 880 Hz. The stereo audition matches this exact output interval."
	span := analysisSpan{400, 1700}
	f.read(t, verifyIssueArgs(f.issue(t, input.ID), "pass", edit.Ref, span, evidence)...)
	var wantVerification = issueVerification{edit.Ref, edit.Digest, edit.Stage, span, "agent", "pass", evidence}
	if got := editorialField[issueVerification](t, f.read(t, "issues", input.ID).body, "verification"); got != wantVerification {
		t.Fatalf("verification lost exact committed evidence: %+v", got)
	}
	assertDecisions(t, f.current, f.read(t, "history"))
	assertSubmitSnapshot(t, beforeBudget, f.read(t, "budget"))
	assertSubmitSnapshot(t, beforeJobs, f.read(t, "jobs"))

	f.approve(t, take, reply)
	render, delivery := f.publish(t, "-3")
	if len(render.Manifest.Chapters) != 2 ||
		render.Manifest.Chapters[0].Scene != "scene:01" || render.Manifest.Chapters[0].EndFrame != 144001 ||
		render.Manifest.Chapters[1].Scene != "scene:02" || render.Manifest.Chapters[1].StartFrame != 150001 ||
		render.Manifest.Chapters[1].EndFrame != 294001 || render.Manifest.Frames != 294001 {
		t.Fatalf("unexpected two-scene timing including the fractional tail and gap: %+v", render.Manifest)
	}
	step := readOperationalNext(t, f.current, f.read(t, "next"))
	assertHandoffMaster(t, step.Delivery, delivery.Ref, delivery.Digest, render.Manifest.programManifest, false)
	f.read(t, deliveryActionArgs(step.Delivery.ListenArgs)...)
	readApproval(t, f.current, f.read(t, "status"), delivery.Ref, "pending")
	f.read(t, heardReviewArgs(delivery.Ref, delivery.Digest, "First 1.7 seconds checked on the program clock.", 0, 1700)...)

	f.logDelivery(t, render)
	f.read(t, "cache", "--clear")
	beforeCold := snapshotTree(t, f.root)
	warmResult, coldResult := f.audit(t, false), f.audit(t, true)
	assertTree(t, f.root, beforeCold)
	for _, tc := range []struct {
		name   string
		result commandResult
		cold   bool
	}{{"verification", warmResult, false}, {"cold reproduction", coldResult, true}} {
		t.Run(tc.name, func(t *testing.T) {
			assertLedgerSuccess(t, tc.result, f.current)
			report := readDeliveryAudit(t, f.current, tc.result)
			assertAuditMaster(t, report, render, delivery, tc.cold)
			assertAuditTakes(t, report, take, reply)
			if len(report.OpenIssues) != 0 || len(report.Repairs) != 1 {
				t.Fatalf("expected only the verified repair in the audit: %+v, %+v", report.OpenIssues, report.Repairs)
			}
			repair := report.Repairs[0]
			if repair.ID != input.ID || repair.Resolution == nil || *repair.Resolution != *producer.Resolution ||
				!slices.Contains(repair.PriorResolutions, *delegated.Resolution) ||
				repair.Verification == nil || *repair.Verification != wantVerification {
				t.Errorf("audit lost the repair's policy, decision or result evidence: %+v", repair)
			}
			assertAuditReview(t, report, delivery.Ref, delivery.Digest, 1700*48, 294001)
			assertAuditApproval(t, report, delivery.Ref, "pending")
			assertAuditApproval(t, report, "scene:01", "approved")
			assertAuditApproval(t, report, "scene:02", "approved")
			assertAuditBudget(t, report, 0, 0, 0, 0)
		})
	}
}

func (f *auditProduction) saveRepairs(t *testing.T, issue editorialIssue) []frozenSummary {
	t.Helper()
	result := frozenRun(t, &f.stagePerformanceFixture, pointOrraRepairs, "--propose", "-")
	options := readFrozenRun(t, result, f.current, f.now, 3)
	labels := []string{"Restore the call", "Bring the notes closer", "Soften the reply"}
	var digests []string
	for i, option := range options {
		detail := readFrozenChoice(t, f.read(t, "show", option.ID), f.current)
		if option.Label != labels[i] || option.PreviewDigest == "" || slices.Contains(digests, option.PreviewDigest) ||
			detail.Policy != issue.Resolution.Policy || detail.Applicability != "applicable" {
			t.Fatalf("option must reopen as distinct labeled stereo evidence under the decision policy: %+v", detail)
		}
		assertFrozenRepairs(t, detail, issue)
		assertSavedWindows(t, detail, analysisSpan{400, 1700})
		wav := f.exportProposal(t, option.ID)
		rate, channels, pcm := readListenWAV(t, wav)
		if rate != 48000 || channels != 2 || len(pcm) != 2*1300*48 || listenPeak(pcm) == 0 {
			t.Fatalf("expected 62400 audible stereo frames in option %s", option.Label)
		}
		digests = append(digests, option.PreviewDigest)
	}
	t.Logf("saved stereo repair previews under %s: %v", issue.Resolution.Policy, digests)
	return options
}

func (f *auditProduction) exportProposal(t *testing.T, id string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "preview.wav")
	f.read(t, "listen", id, "--out", out)
	wav, err := os.ReadFile(out)
	requireOK(t, err)
	return wav
}

// Count positive-going zero crossings in the left output channel. The fixture
// contains isolated tones, and the window stays clear of their fade boundaries.
func assertSampleTone(t *testing.T, pcm []int16, startMS, endMS, wantHz int) {
	t.Helper()
	start, end := startMS*48, endMS*48
	var crossings int
	for frame := start + 1; frame < end; frame++ {
		if pcm[2*(frame-1)] <= 0 && pcm[2*frame] > 0 {
			crossings++
		}
	}
	measured := float64(crossings*1000) / float64(endMS-startMS)
	if measured < float64(wantHz)*0.97 || measured > float64(wantHz)*1.03 {
		t.Fatalf("measured %.2f Hz from committed samples at %d–%d ms, want %d Hz within 3%%", measured, startMS, endMS, wantHz)
	}
	t.Logf("committed samples at %d–%d ms: %.2f Hz", startMS, endMS, measured)
}

func (f *auditProduction) publish(t *testing.T, gain string) (masteredProgram, publishedDelivery) {
	t.Helper()
	render := f.renderDelivery(t, gain)
	delivery := readDelivery(t, programFixture{immutableClipFixture: f.immutableClipFixture}, f.read(t, "publish", render.Ref))
	fresh := f.read(t, "show", delivery.Ref)
	if editorialField[string](t, fresh.body, "digest") != render.Digest || delivery.Digest != render.Digest {
		t.Fatalf("published delivery did not reopen with the selected master bytes: %s", fresh.body)
	}
	return render, delivery
}

func (f *auditProduction) renderDelivery(t *testing.T, gain string) masteredProgram {
	t.Helper()
	render := readMasteredProgram(t, programFixture{immutableClipFixture: f.immutableClipFixture},
		f.read(t, "render", "program", "--gain-db", gain))
	_, _, pcm := readListenWAV(t, f.exportArtifact(t, render.programArtifact))
	if len(pcm) != 2*render.Manifest.Frames {
		t.Fatalf("master export's exact frame count disagrees with the manifest: %d", len(pcm)/2)
	}
	for _, chapter := range render.Manifest.Chapters {
		artifact := render.ChapterArtifacts[strings.TrimPrefix(chapter.Scene, "scene:")]
		assertListenStereo(t, f.exportArtifact(t, artifact), pcm[2*chapter.StartFrame:2*chapter.EndFrame])
	}
	return render
}

func (f *auditProduction) logDelivery(t *testing.T, render masteredProgram) {
	t.Helper()
	t.Logf("master %s, %d frames", render.Digest, render.Manifest.Frames)
	for _, chapter := range render.Manifest.Chapters {
		artifact := render.ChapterArtifacts[strings.TrimPrefix(chapter.Scene, "scene:")]
		t.Logf("%s [%d,%d): dry %s, rendered %s, exported %s",
			chapter.Scene, chapter.StartFrame, chapter.EndFrame, chapter.DryDigest, chapter.RenderedDigest, artifact.Digest)
	}
}

func readDeliveryAudit(t *testing.T, current projectIdentity, result commandResult) deliveryAudit {
	t.Helper()
	if result.status != 0 && result.Error.Code == "USAGE" {
		t.Fatalf("the public delivery audit rejected its documented arguments: %s", result.body)
	}
	if result.projectIdentity != current {
		t.Errorf("audit identity = %+v, want %+v", result.projectIdentity, current)
	}
	if result.stdoutBytes > 64*1024 || bytes.Contains(result.body, []byte("data:audio/")) ||
		bytes.Contains(result.body, []byte(quoteEvalOpenRouterKey)) {
		t.Fatalf("audit must be a compact summary without embedded media or credentials (%d bytes)", result.stdoutBytes)
	}
	var report deliveryAudit
	requireOK(t, json.Unmarshal(result.body, &report))
	return report
}

func assertAuditMaster(t *testing.T, report deliveryAudit, render masteredProgram, delivery publishedDelivery, cold bool) {
	t.Helper()
	if report.Master.Ref != delivery.Ref || report.Master.Digest != render.Digest ||
		report.Master.Frames != render.Manifest.Frames || report.Master.Status != "verified" {
		t.Errorf("audit master = %+v, want verified %s with digest %s and %d frames", report.Master, delivery.Ref, render.Digest, render.Manifest.Frames)
	}
	assertAuditChapters(t, report.Chapters, render)
	if !cold {
		if report.Cold != nil {
			t.Error("ordinary audit unexpectedly reported a cold reproduction")
		}
		return
	}
	if report.Cold == nil || report.Cold.Status != "reproduced" ||
		report.Cold.Digest != render.Digest || report.Cold.Frames != render.Manifest.Frames {
		t.Fatalf("cold audit must independently reproduce the exact mastered output: %+v", report.Cold)
	}
	assertAuditChapters(t, report.Cold.Chapters, render)
}

func assertAuditChapters(t *testing.T, chapters []auditChapter, render masteredProgram) {
	t.Helper()
	if len(chapters) != len(render.Manifest.Chapters) {
		t.Fatalf("audit chapter roster = %+v, want %+v", chapters, render.Manifest.Chapters)
	}
	for i, chapter := range chapters {
		want := render.Manifest.Chapters[i]
		digest := render.ChapterArtifacts[strings.TrimPrefix(want.Scene, "scene:")].Digest
		if chapter.Scene != want.Scene || chapter.SceneRevision != want.SceneRevision ||
			chapter.DryDigest != want.DryDigest || chapter.RenderedDigest != want.RenderedDigest ||
			chapter.StartFrame != want.StartFrame || chapter.EndFrame != want.EndFrame || chapter.ArtifactDigest != digest {
			t.Errorf("audit chapter %d lost hashes, provenance or exact bounds: %+v, want %+v and artifact %s", i, chapter, want, digest)
		}
	}
}

func assertAuditTakes(t *testing.T, report deliveryAudit, want ...recordingView) {
	t.Helper()
	var got []auditTake
	for _, chapter := range report.Chapters {
		for _, take := range chapter.SelectedTakes {
			if take.Scene != chapter.Scene {
				t.Errorf("selection %+v belongs to the wrong chapter %+v", take, chapter.programChapter)
			}
			got = append(got, take)
		}
	}
	if len(want) != len(got) {
		t.Fatalf("audit selected takes = %+v, want %d selections", got, len(want))
	}
	for i, take := range want {
		actual := got[i]
		if actual.Ref != take.Ref || actual.Job != take.Job || actual.Origin != take.Origin ||
			actual.Digest != take.Digest || actual.Frames != take.Frames || actual.SourcePath != take.SourcePath {
			t.Errorf("audit selection %d = %+v, want provenance from %+v", i, actual, take)
		}
		if take.Origin == "imported" && (actual.RequestStatus != "unassessed" || actual.RequestDigest != "") {
			t.Errorf("imported selection acquired a provider request: %+v", actual)
		}
	}
}

func assertAuditReview(t *testing.T, report deliveryAudit, ref, digest string, covered, frames int) {
	t.Helper()
	for _, review := range report.Review {
		if review.Ref == ref {
			expected := auditReview{Heard: []reviewFrames{{StartFrame: 0, EndFrame: covered}},
				Uncovered: []reviewFrames{{StartFrame: covered, EndFrame: frames}}}
			if review.Digest != digest || review.Stage != "delivery" || review.Status != "partial" ||
				review.CoveredFrames == nil || *review.CoveredFrames != covered || review.TotalFrames != frames ||
				!reflect.DeepEqual(review.Heard, expected.Heard) || !reflect.DeepEqual(review.Uncovered, expected.Uncovered) {
				t.Errorf("audit review = %+v, want heard %v and uncovered %v on exact delivery", review, expected.Heard, expected.Uncovered)
			}
			return
		}
	}
	t.Errorf("audit omitted delivery review for %s", ref)
}

func assertAuditApproval(t *testing.T, report deliveryAudit, target, state string) {
	t.Helper()
	for _, approval := range report.Approvals {
		if approval.Target != target {
			continue
		}
		if approval.State != state || state == "pending" && approval.Decision != nil ||
			state == "approved" && (approval.Decision == nil || approval.Decision.Target != target ||
				approval.Decision.Actor != "producer" || approval.Decision.AttributionSource != "agent_reported") {
			t.Errorf("audit approval for %s = %+v, want %s with its actual attributed scope", target, approval, state)
		}
		return
	}
	t.Errorf("audit omitted approval target %s", target)
}

func assertAuditBudget(t *testing.T, report deliveryAudit, limit, confirmed, held, pending int64) {
	t.Helper()
	if len(report.Billing.Budget) == 0 {
		t.Fatal("audit omitted the budget")
	}
	for field, want := range map[string]int64{"limit_micros": limit, "confirmed_micros": confirmed,
		"held_micros": held, "available_micros": limit - confirmed - held, "pending": pending} {
		if got := editorialField[int64](t, report.Billing.Budget, field); got != want {
			t.Errorf("audit %s = %d, want %d", field, got, want)
		}
	}
}

func assertAuditFinding(t *testing.T, report deliveryAudit, code, target, action string) {
	t.Helper()
	for _, finding := range report.Findings {
		if finding.Code == code && finding.Target == target {
			if strings.TrimSpace(finding.Hint) == "" ||
				(!slices.Contains(finding.NextArgs, action) && !regexp.MustCompile(action).MatchString(finding.Hint)) {
				t.Errorf("finding for %s needs actionable recovery for %s: %+v", target, code, finding)
			}
			return
		}
	}
	t.Errorf("audit omitted %s for %s: %+v", code, target, report.Findings)
}

func Test_CUE_212_AuditSeparatesMediaAndSelectionFailuresFromHumanReview(t *testing.T) {
	f := newAuditProduction(t, "integrated-scene@1")
	f.addScene(t, "01", "Watch", "Room", "The line is open.", false)
	f.addScene(t, "02", "Return", "Hall", "Can you hear me?", false)
	source := wireReferenceWAV(60001, 2000)
	first := f.takeIn(t, "01", "watch", source)
	other := f.takeIn(t, "01", "alternate", wireReferenceWAV(58000, 3000))
	second := f.takeIn(t, "02", "return", wireReferenceWAV(50000, -2000))
	f.approve(t, first, second)
	render, delivery := f.publish(t, "-4")
	f.read(t, heardReviewArgs(delivery.Ref, delivery.Digest, "Listened up to the pause.", 0, 900)...)
	check := func(t *testing.T) deliveryAudit {
		t.Helper()
		before := snapshotTree(t, f.root)
		result := f.audit(t, true)
		assertTree(t, f.root, before)
		return readDeliveryAudit(t, f.current, result)
	}
	t.Run("intact with partial review and no delivery verdict", func(t *testing.T) {
		report := check(t)
		assertAuditMaster(t, report, render, delivery, true)
		assertAuditApproval(t, report, delivery.Ref, "pending")
		assertAuditReview(t, report, delivery.Ref, delivery.Digest, 900*48, render.Manifest.Frames)
		if len(report.Findings) != 0 {
			t.Errorf("unexpected technical or billing failures in intact project: %+v", report.Findings)
		}
	})
	t.Run("missing chapter can be reproduced without stored outputs", func(t *testing.T) {
		f.read(t, "cache", "--clear")
		chapter := render.ChapterArtifacts["02"]
		for _, digest := range []string{chapter.Digest, render.Digest} {
			path := savedMediaByDigest(t, f.root, digest)
			missing := filepath.Join(t.TempDir(), "aside.wav")
			requireOK(t, os.Rename(path, missing))
			defer func() { requireOK(t, os.Rename(missing, path)) }()
		}
		report := check(t)
		assertAuditFinding(t, report, "MISSING_CHAPTER", chapter.Ref, "render")
		if report.Master.Status == "verified" || report.Cold == nil || report.Cold.Status != "reproduced" ||
			report.Cold.Digest != render.Digest || report.Cold.Frames != render.Manifest.Frames {
			t.Fatalf("lost outputs must be distinct from reproducing their samples: %+v %+v", report.Master, report.Cold)
		}
		assertAuditChapters(t, report.Cold.Chapters, render)
	})
	t.Run("altered source even with intact published bytes", func(t *testing.T) {
		restore := damageRetainedRecording(t, f.root, source)
		defer restore()
		report := check(t)
		assertAuditFinding(t, report, "ALTERED_SOURCE", first.Ref, "(?i)restore|import")
		if report.Cold == nil || report.Cold.Status == "reproduced" {
			t.Errorf("audit trusted the saved result after source corruption: %+v", report.Cold)
		}
	})
	input := bellIssue(first)
	path := filepath.Join(t.TempDir(), "open.json")
	writeIssueInput(t, path, input)
	open := readIssue(t, f.current, f.read(t, "issue", "01", path))
	t.Run("unresolved finding is not a completed repair", func(t *testing.T) {
		report := check(t)
		if len(report.OpenIssues) != 1 || report.OpenIssues[0].ID != open.ID || report.OpenIssues[0].Ref != first.Ref ||
			report.OpenIssues[0].Scene != first.Scene || report.OpenIssues[0].IssueVersion != open.IssueVersion || len(report.Repairs) != 0 {
			t.Errorf("expected the outstanding issue on the correct version: %+v %+v", report.OpenIssues, report.Repairs)
		}
	})
	f.write(t, selectionArgs("01", other.Ref, f.current.Revision, "Choose the shorter pause.")...)
	readApproval(t, f.current, f.read(t, "status"), first.Scene, "stale")
	t.Run("obsolete selection and stale approval", func(t *testing.T) {
		before := snapshotTree(t, f.root)
		result := f.audit(t, true)
		assertTree(t, f.root, before)
		fresh := f.renderDelivery(t, "-4")
		report := readDeliveryAudit(t, f.current, result)
		assertAuditFinding(t, report, "OBSOLETE_SELECTION", first.Scene, "render")
		assertAuditFinding(t, report, "STALE_APPROVAL", first.Scene, "decide")
		assertAuditApproval(t, report, first.Scene, "stale")
		assertAuditApproval(t, report, second.Scene, "approved")
		if report.Cold == nil || report.Cold.Status == "reproduced" || report.Cold.Digest == render.Digest ||
			report.Cold.Digest != fresh.Digest || report.Cold.Frames != fresh.Manifest.Frames {
			t.Errorf("expected independent reproduction to detect the new selection: %+v", report.Cold)
		}
	})
}
