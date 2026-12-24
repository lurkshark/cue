package evals_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"
)

const (
	firstAssemblyReason = "Leave the kitchen bell behind the dialogue."
	laterAssemblyReason = "Choose the closer kitchen bell and reverse the approach."
	causewayReason      = "Bring up only the causeway bell."
	kitchenRecallReason = "Recall the distant kitchen bell and keep the causeway direction."
)

type assemblyHistoryRow struct {
	ID            string   `json:"id"`
	Actor         string   `json:"actor"`
	Reason        string   `json:"reason"`
	Active        *bool    `json:"active"`
	Parent        string   `json:"parent"`
	ChangedScenes []string `json:"changed_scenes"`
}

type historicalAssembly struct {
	Order       []string          `json:"order"`
	GapMS       int               `json:"gap_ms"`
	GapBeforeMS map[string]int    `json:"gap_before_ms"`
	DryPins     map[string]string `json:"dry_pins"`
	Transitions []json.RawMessage `json:"transitions"`
	Placements  []assemblySetting `json:"placements"`
}

type assemblySetting struct {
	ID       string  `json:"id"`
	SoundID  string  `json:"sound_id"`
	Chapter  string  `json:"chapter"`
	AtMS     int     `json:"at_ms"`
	OffsetMS int     `json:"offset_ms"`
	GainDB   float64 `json:"gain_db"`
}

func Test_CUE_137_DirectAndProposedVersionsShareHistoryAndKeepTheirAudio(t *testing.T) {
	f := newAssemblyHistoryFixture(t)
	f.cache, f.now = t.TempDir(), f.now.Add(2*time.Hour)
	query := frozenRun(t, f.host(), `report(project.program.history())`, "-")
	assertLedgerSuccess(t, query, f.current)
	var hosted []assemblyHistoryRow
	requireOK(t, json.Unmarshal(workingPreviewReports(t, query, 1)[0], &hosted))

	rows := f.history(t)
	if !reflect.DeepEqual(hosted, rows) {
		t.Fatalf("hosted program history = %+v, CLI program history = %+v", hosted, rows)
	}
	assertAssemblyHistoryChain(t, rows, firstAssemblyReason, laterAssemblyReason, causewayReason)
	assertImpactSet(t, "changed scenes for the causeway gain", rows[2].ChangedScenes, "scene:z-middle")

	before := f.check(t)
	read := frozenRun(t, f.host(), fmt.Sprintf(`
p = project.program
old = p.at(%q)
chapter = p.at(%q, "01")
report(old)
report(chapter)
report(p.at(%q, "a-last")["gap_before_ms"])
old["order"][0] = "01"
old["placements"][0]["gain_db"] = -40
chapter["gap_before_ms"]["01"] = 73
chapter["placements"][0]["offset_ms"] = 300
original = p.at(%q)
report(original)
report(p.at(%q, "01"))
report(p.edit())
p.set_edit(original)
report(p.render())
`, rows[0].ID, rows[0].ID, rows[0].ID, rows[0].ID, rows[0].ID), "-")
	assertLedgerSuccess(t, read, f.current)
	reports := workingPreviewReports(t, read, 7)
	var full, chapter, rereadFull, rereadChapter, live historicalAssembly
	for i, into := range map[int]*historicalAssembly{0: &full, 1: &chapter, 3: &rereadFull, 4: &rereadChapter, 5: &live} {
		requireOK(t, json.Unmarshal(reports[i], into))
	}
	var absentGap map[string]int
	requireOK(t, json.Unmarshal(reports[2], &absentGap))
	if !slices.Equal(full.Order, []string{"z-middle", "a-last", "01"}) || full.GapMS != 19 ||
		!reflect.DeepEqual(full.GapBeforeMS, map[string]int{"01": 0}) ||
		full.DryPins["01"] != f.scenes[0].dryDigest || len(full.DryPins) != 3 ||
		len(full.Transitions) != 1 || !slices.Equal(full.Placements, firstAssemblyPlacements) {
		t.Fatalf("historical assembly lost saved settings: %+v", full)
	}
	var transition struct {
		From      string `json:"from"`
		To        string `json:"to"`
		OverlapMS int    `json:"overlap_ms"`
	}
	requireOK(t, json.Unmarshal(full.Transitions[0], &transition))
	if transition.From != "z-middle" || transition.To != "a-last" || transition.OverlapMS != 10 {
		t.Errorf("historical assembly lost the original transition: %+v", transition)
	}
	if !reflect.DeepEqual(chapter.GapBeforeMS, map[string]int{"01": 0}) ||
		!reflect.DeepEqual(chapter.DryPins, map[string]string{"01": f.scenes[0].dryDigest}) ||
		!slices.Equal(chapter.Placements, firstAssemblyPlacements[:1]) ||
		len(chapter.Transitions) != 0 || absentGap == nil || len(absentGap) != 0 {
		t.Fatalf("chapter lookup lost the explicit zero or included unrelated overrides: %+v, absent gap %v", chapter, absentGap)
	}
	if !reflect.DeepEqual(rereadFull, full) || !reflect.DeepEqual(rereadChapter, chapter) || !reflect.DeepEqual(live, f.live) {
		t.Fatal("mutating an historical value changed a later lookup or the live edit")
	}
	var replay struct{ Digest string }
	requireOK(t, json.Unmarshal(reports[6], &replay))
	if replay.Digest != f.original.Digest {
		t.Errorf("rendering the recalled complete plan produced %s, want %s", replay.Digest, f.original.Digest)
	}
	if got := f.check(t); !reflect.DeepEqual(got, before) {
		t.Fatalf("history inspection changed the active program: %+v", got)
	}
	if got := f.history(t); !reflect.DeepEqual(got, rows) {
		t.Fatalf("history IDs or metadata changed after reopening: %+v", got)
	}

	// The retained artifacts remain addressable with a new cache after expiry.
	f.exportArtifact(t, f.original.programArtifact)
	detail := readFrozenChoice(t, f.host().call(t, "show", f.selected.ID), f.current)
	assertSavedWindows(t, detail, assemblyHistoryWindow)
	assertFrozenPlayback(t, f.host(), detail, f.selectedPCM, []analysisSpan{assemblyHistoryWindow})
}

func Test_CUE_138_RecallOneChapterAsANewCandidateAndKeepCurrentDirection(t *testing.T) {
	f := newAssemblyHistoryFixture(t)
	rows := f.history(t)
	assertAssemblyHistoryChain(t, rows, firstAssemblyReason, laterAssemblyReason, causewayReason)
	prior := rows[2].ID
	causeway := f.scenes[1]
	call := func(args ...string) commandResult { return f.host().call(t, args...) }
	for _, target := range []string{"voice:dispatcher", "script:" + causeway.id, causeway.take.Ref, causeway.take.Scene} {
		approveTarget(t, f.current, call, target)
	}
	decision := readApproval(t, f.current, call("status"), causeway.take.Scene, "approved")
	ledger := readDecisions(t, f.current, call("history", causeway.take.Scene))
	before := f.render(t, "render", "program")

	// Independently author the expected combination from the same live edit.
	control := assemblyDraft + `
edit["gap_before_ms"]["01"] = 0
edit["placements"] = [
    {"id": "kitchen-bell", "sound_id": "motif", "chapter": "01", "offset_ms": 100, "gain_db": -12},
] + [s for s in edit["placements"] if s.get("chapter") != "01"]
p.set_edit(edit)
report(p.edit())
report(p.render())
`
	expected := frozenRun(t, f.host(), control, "-")
	assertLedgerSuccess(t, expected, f.current)
	reports := workingPreviewReports(t, expected, 2)
	var wantEdit historicalAssembly
	var wantAudio struct{ Digest string }
	requireOK(t, json.Unmarshal(reports[0], &wantEdit))
	requireOK(t, json.Unmarshal(reports[1], &wantAudio))
	if wantAudio.Digest == "" || wantAudio.Digest == before.Digest || wantAudio.Digest == f.original.Digest {
		t.Fatalf("control must combine earlier kitchen and later causeway into distinct audio: %s", expected.body)
	}

	option := f.saveOption(t, recallAssemblyChapter(rows[0].ID, "01"), "Distant kitchen bell")
	if option.PreviewDigest != wantAudio.Digest {
		t.Errorf("recalled candidate digest = %s, want %s", option.PreviewDigest, wantAudio.Digest)
	}
	if got := f.check(t); got.Digest != before.Digest || !reflect.DeepEqual(f.history(t), rows) {
		t.Fatal("saving the recall changed the program or added an assembly commit before selection")
	}

	f.applyOption(t, option, kitchenRecallReason)
	f.cache = t.TempDir()
	after := f.render(t, "render", "program")
	if after.Digest != wantAudio.Digest {
		t.Fatalf("recalled program = %s, want %s", after.Digest, wantAudio.Digest)
	}
	if after.Manifest.Chapters[1] != before.Manifest.Chapters[1] || after.Manifest.Chapters[2].StartFrame != before.Manifest.Chapters[2].StartFrame-27*programFramesPerMS {
		t.Fatalf("recall must retain the causeway and restore the explicit kitchen gap: %+v", after.Manifest.Chapters)
	}
	if got := readAssemblyEdit(t, f); !reflect.DeepEqual(got, wantEdit) {
		t.Fatalf("recall dropped live order, transition or sounds: got %+v, want %+v", got, wantEdit)
	}
	rows = f.history(t)
	assertAssemblyHistoryChain(t, rows, firstAssemblyReason, laterAssemblyReason, causewayReason, kitchenRecallReason)
	if rows[3].Parent != prior {
		t.Fatalf("recalled assembly parent = %q, want previous live version %q", rows[3].Parent, prior)
	}
	assertImpactSet(t, "changed scenes for the kitchen recall", rows[3].ChangedScenes, "scene:01")
	if got := readApproval(t, f.current, call("status"), causeway.take.Scene, "approved"); !reflect.DeepEqual(got, decision) {
		t.Errorf("recall changed the causeway decision: got %+v, want %+v", got, decision)
	}
	assertDecisions(t, f.current, call("history", causeway.take.Scene), ledger...)
	_, _, pcm := readListenWAV(t, f.exportArtifact(t, after.programArtifact))
	detail := readFrozenChoice(t, call("show", option.ID), f.current)
	assertFrozenPlayback(t, f.host(), detail, pcm, []analysisSpan{assemblyHistoryWindow})
}

func Test_CUE_138_RejectsStaleRecallAgainstAnOtherwiseValidCurrentAssembly(t *testing.T) {
	f := newAssemblyHistoryFixture(t)
	rows := f.history(t)
	assertAssemblyHistoryChain(t, rows, firstAssemblyReason, laterAssemblyReason, causewayReason)

	// Replace the kitchen dry value and re-pin the live plan before recalling.
	// The old pin must fail independently of the current plan, which still renders.
	kitchen := f.scenes[0]
	trimmed := voiceSampleDigest(pcm16WAV(48000, 2, kitchen.mix[2:]))
	f.applyDirect(t, "new-kitchen-dry", "Trim the first kitchen frame.", assemblyDraft+fmt.Sprintf(`
s = project.scene("01")
raw = s.take("performance").audio
s.set_edit(raw.clip_frames(1, %d))
edit["dry_pins"]["01"] = %q
p.set_edit(edit)
`, len(kitchen.mix)/2, trimmed))
	before, history := f.check(t), f.history(t)
	assertProposalCount(t, f.host().call(t, "proposals"), f.current, 1)
	result := frozenRun(t, f.host(), recallAssemblyChapter(rows[0].ID, "01")+assemblyNomination("Stale kitchen pin"),
		"--propose", "-")
	assertPlaybackFailure(t, result, "INVALID_PROGRAM_PLAN", "dry")
	assertSceneErrorSubject(t, result, "01")
	assertNoHostedReports(t, result)
	assertProposalCount(t, f.host().call(t, "proposals"), f.current, 1)
	if got := f.check(t); !reflect.DeepEqual(got, before) || !reflect.DeepEqual(f.history(t), history) {
		t.Fatal("stale chapter recall changed the live program or its history")
	}
}

func Test_CUE_138_MissingAssemblyVersionNamesTheIDAndPointsToHistory(t *testing.T) {
	f := newProgramFixture(t, "integrated-scene@1")
	host := stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
	before := f.check(t)
	for _, call := range []string{`p.at("missing-version")`, `p.at("missing-version", "01")`} {
		t.Run(call, func(t *testing.T) {
			result := frozenRun(t, &host, `p = project.program
report(`+call+`)
`, "-")
			assertPlaybackFailure(t, result, "PROGRAM_EDIT_NOT_FOUND", "history")
			assertSceneErrorSubject(t, result, "missing-version")
			assertNoHostedReports(t, result)
		})
	}
	if got := f.check(t); !reflect.DeepEqual(got, before) {
		t.Fatal("missing history lookup changed the active program")
	}
}

var firstAssemblyPlacements = []assemblySetting{
	{ID: "kitchen-bell", SoundID: "motif", Chapter: "01", OffsetMS: 100, GainDB: -12},
	{ID: "causeway-bell", SoundID: "motif", Chapter: "z-middle", OffsetMS: 60, GainDB: -6},
	{ID: "absolute-bell", SoundID: "motif", AtMS: 1000, GainDB: -18},
}

var assemblyHistoryWindow = analysisSpan{2680, 2760}

type assemblyHistoryFixture struct {
	programFixture
	original    programRender
	selected    frozenSummary
	selectedPCM []int16
	live        historicalAssembly
}

func newAssemblyHistoryFixture(t *testing.T) *assemblyHistoryFixture {
	t.Helper()
	f := &assemblyHistoryFixture{programFixture: newProgramFixture(t, "integrated-scene@1")}
	motif := slices.Repeat([]int16{1900, -1400}, 20*programFramesPerMS)
	f.current = assertSceneWrite(t, f.current, f.call(t, "sound", "motif", programWAV(t, motif)))
	f.applyDirect(t, "original-kitchen", firstAssemblyReason, assemblyDraft+fmt.Sprintf(`
edit["order"] = ["z-middle", "a-last", "01"]
edit["gap_ms"] = 19
edit["gap_before_ms"] = {"01": 0}
edit["dry_pins"] = %s
edit["transitions"] = [{"from": "z-middle", "to": "a-last", "overlap_ms": 10}]
edit["placements"] = [
    {"id": "kitchen-bell", "sound_id": "motif", "chapter": "01", "offset_ms": 100, "gain_db": -12},
    {"id": "causeway-bell", "sound_id": "motif", "chapter": "z-middle", "offset_ms": 60, "gain_db": -6},
    {"id": "absolute-bell", "sound_id": "motif", "at_ms": 1000, "gain_db": -18},
]
p.set_edit(edit)
`, assemblyPins(t, f.scenes...)))
	f.original = f.render(t, "render", "program")
	f.selected = f.saveOption(t, assemblyDraft+`
edit["order"] = ["a-last", "z-middle", "01"]
edit["transitions"] = [{"from": "a-last", "to": "z-middle", "overlap_ms": 14}]
edit["gap_before_ms"]["01"] = 27
edit["placements"][0]["gain_db"] = -3
edit["placements"][0]["offset_ms"] = 120
edit["placements"][2]["gain_db"] = -10
edit["placements"].append(
    {"id": "second-kitchen-bell", "sound_id": "motif", "chapter": "01", "offset_ms": 280}
)
p.set_edit(edit)
`, "Closer kitchen bell")
	f.applyOption(t, f.selected, laterAssemblyReason)
	selected := f.render(t, "render", "program")
	if selected.Digest != f.selected.PreviewDigest || selected.Digest == f.original.Digest {
		t.Fatalf("fixture did not select the new assembly: %+v", selected.Manifest)
	}
	_, _, f.selectedPCM = readListenWAV(t, f.exportArtifact(t, selected.programArtifact))
	f.applyDirect(t, "bring-up-causeway", causewayReason, assemblyDraft+`
for sound in edit["placements"]:
    if sound["id"] == "causeway-bell":
        sound["gain_db"] = -2
p.set_edit(edit)
`)
	f.live = readAssemblyEdit(t, f)
	return f
}

func (f *assemblyHistoryFixture) host() *stagePerformanceFixture {
	return &stagePerformanceFixture{immutableClipFixture: f.immutableClipFixture}
}

func (f *assemblyHistoryFixture) applyDirect(t *testing.T, key, reason, script string) {
	t.Helper()
	result := frozenRun(t, f.host(), script, workingApplyArgs(key, reason, "-")[1:]...)
	readWorkingCommit(t, result, f.current, reason, true)
	f.current = result.projectIdentity
}

func (f *assemblyHistoryFixture) saveOption(t *testing.T, script, label string) frozenSummary {
	t.Helper()
	result := frozenRun(t, f.host(), script+assemblyNomination(label), "--propose", "-")
	return readFrozenRun(t, result, f.current, f.now, 1)[0]
}

func (f *assemblyHistoryFixture) applyOption(t *testing.T, option frozenSummary, reason string) {
	t.Helper()
	result := f.host().call(t, "apply", option.ID, "--reason", reason)
	assertInterviewSuccess(t, result, f.current.Project)
	receipt := decodeFrozenApplyReceipt(t, result)
	if receipt.Proposal != option.ID || receipt.Reason != reason || receipt.PriorRevision != f.current.Revision ||
		receipt.Revision != result.Revision || result.Revision == f.current.Revision {
		t.Fatalf("expected a committed assembly from %s, got %s", option.ID, result.body)
	}
	f.current = result.projectIdentity
}

func (f *assemblyHistoryFixture) history(t *testing.T) []assemblyHistoryRow {
	t.Helper()
	result := f.host().call(t, "history", "program")
	assertLedgerSuccess(t, result, f.current)
	var response struct{ History []assemblyHistoryRow }
	requireOK(t, json.Unmarshal(result.body, &response))
	return response.History
}

func assertAssemblyHistoryChain(t *testing.T, rows []assemblyHistoryRow, reasons ...string) {
	t.Helper()
	if len(rows) != len(reasons) {
		t.Fatalf("expected %d assembly commits, got %+v", len(reasons), rows)
	}
	seen := make(map[string]bool)
	parent := ""
	for i, row := range rows {
		if row.ID == "" || seen[row.ID] || row.Parent != parent || row.Actor != "agent" ||
			row.Reason != reasons[i] || row.Active == nil || *row.Active != (i == len(rows)-1) || len(row.ChangedScenes) == 0 {
			t.Fatalf("invalid history entry %d: %+v, expected parent %q and reason %q", i, row, parent, reasons[i])
		}
		seen[row.ID], parent = true, row.ID
	}
}

func readAssemblyEdit(t *testing.T, f *assemblyHistoryFixture) historicalAssembly {
	t.Helper()
	result := frozenRun(t, f.host(), `report(project.program.edit())`, "-")
	assertLedgerSuccess(t, result, f.current)
	var edit historicalAssembly
	requireOK(t, json.Unmarshal(workingPreviewReports(t, result, 1)[0], &edit))
	return edit
}

func assemblyNomination(label string) string {
	return fmt.Sprintf(`
candidate = project.candidate(label=%q)
candidate.listen(%d, %d)
candidate.propose()
`, label, assemblyHistoryWindow.StartMS, assemblyHistoryWindow.EndMS)
}

func recallAssemblyChapter(version, chapter string) string {
	return assemblyDraft + fmt.Sprintf(`
chapter = %q
prior = p.at(%q, chapter)
edit["gap_before_ms"].pop(chapter, None)
edit["gap_before_ms"].update(prior["gap_before_ms"])
edit["dry_pins"].update(prior["dry_pins"])
edit["placements"] = prior["placements"] + [s for s in edit["placements"] if s.get("chapter") != chapter]
p.set_edit(edit)
`, chapter, version)
}
