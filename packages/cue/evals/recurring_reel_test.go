package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	recurringSampleMS   = 83
	recurringFoyerMS    = 270
	recurringEchoMS     = 151
	recurringEmbeddedMS = 360
	recurringArchiveMS  = 770
	recurringBeforeMS   = 19
	recurringAfterMS    = 28
	recurringLeadMS     = 73
	recurringFirstMS    = 950
	recurringSecondMS   = 1150
	recurringChapterMS  = recurringLeadMS + recurringFirstMS + 61
)

type recurringHit struct {
	Method     string `json:"method"`
	Scene      string `json:"scene"`
	Placement  string `json:"placement"`
	DryDigest  string `json:"dry_digest"`
	SceneStart int    `json:"scene_start_frame"`
	Start      int    `json:"start_frame"`
	DirectEnd  int    `json:"direct_end_frame"`
	End        int    `json:"end_frame"`
	Uncertain  *bool  `json:"uncertain"`
	Treatment  struct {
		GainDB    *float64 `json:"gain_db"`
		Pan       *float64 `json:"pan"`
		Acoustics struct {
			Reflections []struct {
				DelayMS int     `json:"delay_ms"`
				GainDB  float64 `json:"gain_db"`
				Pan     float64 `json:"pan"`
			} `json:"reflections"`
		} `json:"acoustics"`
	} `json:"treatment"`
}

type recurringReelView struct {
	Path        string         `json:"path"`
	Occurrences []recurringHit `json:"occurrences"`
	Index       []struct {
		batchIndexEntry
		GainDB *float64 `json:"gain_db"`
	} `json:"index"`
	Diagnostics []recurringDiagnostic `json:"diagnostics"`
}

type recurringDiagnostic struct {
	Code string `json:"code"`
	Hint string `json:"hint"`
}

func Test_CUE_132_VerifiedPlacementsReportDryIdentityTreatmentAndBothClocks(t *testing.T) {
	f := newRecurringReelFixture(t)
	result := f.reel(t, "--program", f.manifest, "--before-ms", "19", "--after-ms", "28")
	view := readRecurringReel(t, result)
	known := make(map[string]recurringHit)
	for i, hit := range view.Occurrences {
		if hit.Method == "manifest" {
			known[hit.Placement] = hit
			assertRecurringExcerpt(t, view, i, voiceSampleDigest(f.masterWAV),
				hit.Start-recurringBeforeMS*reelFramesPerMS, hit.End+recurringAfterMS*reelFramesPerMS)
		}
	}
	if len(known) != 2 {
		t.Fatalf("expected two exact placements of the extracted asset, got %+v", view.Occurrences)
	}
	foyer := known["foyer"]
	assertRecurringPlacement(t, foyer, f.sampleDigest, "scene:01", recurringFoyerMS, recurringLeadMS,
		recurringEchoMS, -4, 0.5)
	reflections := foyer.Treatment.Acoustics.Reflections
	if len(reflections) != 1 || reflections[0].DelayMS != recurringEchoMS || reflections[0].GainDB != -6 || reflections[0].Pan != -1 {
		t.Errorf("expected the foyer reflection settings, got %+v", reflections)
	}
	archive := known["archive"]
	assertRecurringPlacement(t, archive, f.sampleDigest, "scene:radio", recurringArchiveMS, recurringChapterMS,
		0, -3, -0.55)
	if len(archive.Treatment.Acoustics.Reflections) != 0 {
		t.Errorf("archive acquired a different placement's reflection: %+v", archive)
	}

	// The same basename and a scaled copy are good search evidence but carry a different dry digest.
	other := filepath.Join(t.TempDir(), filepath.Base(f.sample))
	scaled := slices.Clone(f.signal)
	for i := range scaled {
		scaled[i] /= 2
	}
	requireOK(t, os.WriteFile(other, pcm16WAV(reelRate, 2, scaled), 0o600))
	otherReel := readRecurringReel(t, runRecordingCommand(t, "reel", f.master, other, "--program", f.manifest))
	if len(otherReel.Occurrences) == 0 {
		t.Fatal("the scaled sample should still produce waveform evidence")
	}
	for _, hit := range otherReel.Occurrences {
		if hit.Method == "manifest" {
			t.Errorf("unrelated dry audio claimed a manifest placement: %+v", hit)
		}
	}
}

func Test_CUE_132_RawMediaReportsUncertainMatchesWithoutPlacementClaims(t *testing.T) {
	const atMS, leftContext, rightContext = 137, 9, 14
	sample := recurringSignal(28, recurringSampleMS)
	interference := recurringSignal(31, recurringSampleMS)
	program := make([]int16, 2*325*reelFramesPerMS)
	for i, value := range sample {
		program[2*atMS*reelFramesPerMS+i] = value/2 + interference[i]/2
	}
	target := programWAV(t, program)
	sampleFile := programWAV(t, sample)
	digest := voiceSampleDigest(pcm16WAV(reelRate, 2, program))
	baseline := readListeningCandidates(t, runRecordingCommand(t, "windows", target, "--sound", sampleFile), digest, 325)
	if len(baseline) != 1 || baseline[0].StartMS != atMS || baseline[0].Uncertain == nil || !*baseline[0].Uncertain {
		t.Fatalf("fixture must produce one weak waveform hit: %+v", baseline)
	}
	view := readRecurringReel(t, runRecordingCommand(t, "reel", target, sampleFile,
		"--before-ms", "9", "--after-ms", "14"))
	if len(view.Occurrences) != 1 {
		t.Fatalf("expected one masked resemblance, got %+v", view.Occurrences)
	}
	hit := view.Occurrences[0]
	if hit.Method != "similarity" || hit.Placement != "" || hit.Uncertain == nil || !*hit.Uncertain ||
		hit.Start != atMS*reelFramesPerMS || hit.End != (atMS+recurringSampleMS)*reelFramesPerMS {
		t.Fatalf("expected one explicitly uncertain approximate match on the file clock, got %+v", hit)
	}
	assertRecurringExcerpt(t, view, 0, digest,
		(atMS-leftContext)*reelFramesPerMS, (atMS+recurringSampleMS+rightContext)*reelFramesPerMS)
}

func Test_CUE_132_RejectsStaleMasterAndInvalidChapterBounds(t *testing.T) {
	f := newRecurringReelFixture(t)
	masterPCM := slices.Clone(f.pcm)
	masterPCM[0] = 1 // Keep format and length unchanged while invalidating the byte digest.
	for _, tc := range []struct {
		name, master, manifest string
	}{
		{"master digest", programWAV(t, masterPCM), f.manifest},
		{"chapter end past EOF", f.master, f.changeChapterBounds(t, 0, len(f.pcm)/2+1)},
		{"reversed chapter", f.master, f.changeChapterBounds(t, 40, 39)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "reel")
			result := runRecordingCommand(t, "reel", tc.master, f.sample, "--program", tc.manifest, "--out", out)
			assertSceneRejection(t, result, "INVALID_REEL_MANIFEST")
			var diagnostic struct{ Error struct{ Subject string } }
			requireOK(t, json.Unmarshal(result.body, &diagnostic))
			if diagnostic.Error.Subject != tc.manifest {
				t.Errorf("error.subject = %q, want manifest path %q", diagnostic.Error.Subject, tc.manifest)
			}
			if _, err := os.Lstat(out); !os.IsNotExist(err) {
				t.Errorf("invalid manifest created the export destination: %v", err)
			}
		})
	}
}

func Test_CUE_133_ManualAndLabeledSelectionsShareStereoReelAndLevelMatching(t *testing.T) {
	const quietMS, loudMS, durationMS = 15, 52, 12
	const frames = reelFramesPerMS
	pcm := make([]int16, 2*80*frames)
	copy(pcm[2*quietMS*frames:], slices.Repeat([]int16{600, -1200}, durationMS*frames))
	copy(pcm[2*loudMS*frames:], slices.Repeat([]int16{-30000, 15000}, durationMS*frames))
	host := newImmutableClipFixture(t, reelRate, 2, pcm)
	file := programWAV(t, pcm)
	digest := voiceSampleDigest(pcm16WAV(reelRate, 2, pcm))
	args := []string{"reel", file, "--at", "52", "--at", "15", "--duration-ms", "12"}
	work := fmt.Sprintf(`
a = %s
r = review.reel([("Loud / left", a.clip(52, 64)), ("Quiet / right", a.clip(15, 27))], match_level=%%s)
report(r)
listen(r, label="Two readings")
`, clipTakeAudio)

	dry, index := appendStereoReelClip(nil, nil, "", digest, pcm, loudMS*frames, (loudMS+durationMS)*frames)
	dry, _ = appendStereoReelClip(dry, index, "", digest, pcm, quietMS*frames, (quietMS+durationMS)*frames)
	for _, tc := range []struct {
		name, flag, starlark string
	}{
		{"unmatched", "", "False"},
		{"level matched", "--match-level", "True"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := slices.Clone(args)
			if tc.flag != "" {
				query = append(query, tc.flag)
			}
			out := filepath.Join(t.TempDir(), "fresh")
			cli := readRecurringReel(t, runRecordingCommand(t, append(query, "--out", out)...))
			wav := readRecurringExport(t, out, cli.Path)
			preview := host.run(t, host.now, fmt.Sprintf(work, tc.starlark))
			handle := host.readRun(t, preview, "Two readings").Audio[0].Handle
			var hosted recurringReelView
			requireOK(t, json.Unmarshal(workingPreviewReports(t, preview, 1)[0], &hosted))
			if len(cli.Index) != 2 || len(hosted.Index) != 2 {
				t.Fatalf("expected two indexed excerpts, got CLI %+v, hosted %+v", cli.Index, hosted.Index)
			}

			rate, channels, got := readListenWAV(t, wav)
			if rate != reelRate || channels != 2 || len(got) != len(dry) {
				t.Fatalf("expected %d stereo frames at %d Hz, got %d samples at %d Hz with %d channels",
					len(dry)/2, reelRate, len(got), rate, channels)
			}
			assertListenStereo(t, host.export(t, handle), got)
			for i, start := range []int{loudMS, quietMS} {
				assertRecurringExcerpt(t, cli, i, digest, start*frames, (start+durationMS)*frames)
				assertRecurringExcerpt(t, hosted, i, digest, start*frames, (start+durationMS)*frames)
				if hosted.Index[i].Label != []string{"Loud / left", "Quiet / right"}[i] {
					t.Errorf("lost hosted clip label at %d: %+v", i, hosted.Index[i])
				}
				if !reflect.DeepEqual(cli.Index[i].GainDB, hosted.Index[i].GainDB) {
					t.Errorf("CLI and hosted gain differ for clip %d", i)
				}
			}
			if tc.flag == "" {
				assertListenStereo(t, wav, dry)
				return
			}
			assertRecurringMatchedLevels(t, cli, dry, got)
		})
	}

	t.Run("occupied destination", func(t *testing.T) {
		out := t.TempDir()
		writeStory(t, filepath.Join(out, "existing"), "Keep this recording.")
		before := snapshotTree(t, out)
		result := runRecordingCommand(t, append(slices.Clone(args), "--out", out)...)
		assertSceneRejection(t, result, "AUDIO_OUTPUT_EXISTS")
		assertTree(t, out, before)
	})
}

func Test_CUE_133_HostedBeforeAfterRealignsMovedPlacementAndNeedsRangesWhenAbsent(t *testing.T) {
	f := newRecurringReelFixture(t)
	const movedMS = 615
	before := snapshotTree(t, f.root)
	work := stagedScene + `
before = project.base.scene("01").mix.render()
scene.placement("foyer").remove()
`
	withMove := work + fmt.Sprintf(`
scene.place(project.sound("signal").audio, id="foyer", at_ms=%d, anchor="timeline", gain_db=-9, pan=-0.3)
after = scene.mix.render()
r = review.compare(before, after, around="foyer", before_ms=%d, after_ms=%d)
`, movedMS, recurringBeforeMS, recurringAfterMS)
	assertHostedRecurringComparison(t, f, withMove,
		[2]int{recurringFoyerMS - recurringBeforeMS, recurringFoyerMS + recurringSampleMS + recurringEchoMS + recurringAfterMS},
		[2]int{movedMS - recurringBeforeMS, movedMS + recurringSampleMS + recurringAfterMS})

	withoutPlacement := work + "after = scene.mix.render()\n"
	result := f.run(t, f.now, withoutPlacement+`listen(review.compare(before, after, around="foyer"), label="Unresolved")`)
	assertHostedRejection(t, result)
	assertSceneRejection(t, result, "REEL_RANGES_REQUIRED")
	assertSceneErrorSubject(t, result, "foyer")
	assertWorkflowGuidance(t, result.body, "(?i)range")
	assertHostedRecurringComparison(t, f, withoutPlacement+`
r = review.compare(before, after, before_range=[266, 298], after_range=[605, 650])
`, [2]int{266, 298}, [2]int{605, 650})
	assertTree(t, f.root, before)
}

func Test_CUE_134_MergedReelIsChronologicalAndSuppressesReflectionMatches(t *testing.T) {
	f := newRecurringReelFixture(t)
	assertRecurringReflectionCandidate(t, f)
	var cli, hosted recurringReelView
	commandPassed := t.Run("command", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "reel")
		cli = readRecurringReel(t, f.reel(t, "--program", f.manifest, "--before-ms", "19", "--after-ms", "28", "--out", out))
		want := assertMergedRecurringHits(t, f, cli)
		assertListenStereo(t, readRecurringExport(t, out, cli.Path), want)
	})
	hostedPassed := t.Run("hosted", func(t *testing.T) {
		preview := f.run(t, f.now, `
r = review.reel(project.program.render(), project.sound("signal").audio, before_ms=19, after_ms=28)
report(r)
listen(r, label="Signal across rooms")
`)
		receipt := f.readRun(t, preview, "Signal across rooms")
		requireOK(t, json.Unmarshal(workingPreviewReports(t, preview, 1)[0], &hosted))
		want := assertMergedRecurringHits(t, f, hosted)
		assertListenStereo(t, f.export(t, receipt.Audio[0].Handle), want)
	})
	if commandPassed && hostedPassed && !reflect.DeepEqual(hosted.Occurrences, cli.Occurrences) {
		t.Errorf("hosted occurrences differ from the verified manifest query")
	}
}

func assertRecurringReflectionCandidate(t *testing.T, f recurringReelFixture) {
	t.Helper()
	// Exercise the existing public matcher without the manifest. The isolated
	// reflection must contribute a real hit after the direct span.
	result := runRecordingCommand(t, "windows", f.master, "--sound", f.sample)
	candidates := readListeningCandidates(t, result, voiceSampleDigest(f.masterWAV), len(f.pcm)/2/reelFramesPerMS)
	echo := candidateNear(t, candidates, recurringLeadMS+recurringFoyerMS+recurringEchoMS, 1, func(c listeningCandidate) int {
		return c.StartMS
	})
	if echo.StartMS <= recurringLeadMS+recurringFoyerMS+recurringSampleMS || echo.Score == nil || *echo.Score < 0.8 {
		t.Fatalf("fixture needs a strong hit within the reflection alone, got %+v", echo)
	}
}

func Test_CUE_134_UnsearchableSampleRetainsVerifiedPlacementWithDiagnostic(t *testing.T) {
	f := newRecurringReelFixture(t)
	const extensionMS = 2500
	sample := programWAV(t, append(slices.Clone(f.signal), make([]int16, 2*extensionMS*reelFramesPerMS)...))
	f.current = assertSceneWrite(t, f.current, f.call(t, "sound", "long-signal", sample))
	f.commit(t, "trim-long-reference", assemblyDraft+`
edit["placements"][0]["sound_id"] = "long-signal"
edit["placements"][0]["trim_end_ms"] = 2500
p.set_edit(edit)
`)
	master, manifest, wav := recurringProgramFiles(t, f.stagePerformanceFixture)
	if !slices.Equal(wav, f.masterWAV) || extensionMS*reelFramesPerMS <= len(f.pcm)/2 {
		t.Fatal("fixture must retain the same master while its alternate dry sample is longer than that master")
	}
	sampleWAV, err := os.ReadFile(sample)
	requireOK(t, err)
	assertFallback := func(t *testing.T, view recurringReelView) []int16 {
		t.Helper()
		if len(view.Occurrences) != 1 || len(view.Index) != 1 || view.Occurrences[0].Placement != "archive" {
			t.Fatalf("expected the exact trimmed archive placement to remain available, got %+v", view)
		}
		hit := view.Occurrences[0]
		assertRecurringPlacement(t, hit, voiceSampleDigest(sampleWAV), "scene:radio",
			recurringArchiveMS, recurringChapterMS, 0, -3, -0.55)
		if !slices.ContainsFunc(view.Diagnostics, func(d recurringDiagnostic) bool {
			return d.Code == "SIMILARITY_UNAVAILABLE" && strings.TrimSpace(d.Hint) != ""
		}) {
			t.Errorf("expected actionable similarity diagnostic alongside the verified placement, got %+v", view.Diagnostics)
		}
		start, end := hit.Start-recurringBeforeMS*reelFramesPerMS, hit.End+recurringAfterMS*reelFramesPerMS
		assertRecurringExcerpt(t, view, 0, voiceSampleDigest(wav), start, end)
		return f.pcm[2*start : 2*end]
	}
	t.Run("command", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "reel")
		view := readRecurringReel(t, runRecordingCommand(t, "reel", master, sample, "--program", manifest,
			"--before-ms", "19", "--after-ms", "28", "--out", out))
		assertListenStereo(t, readRecurringExport(t, out, view.Path), assertFallback(t, view))
	})
	t.Run("hosted", func(t *testing.T) {
		result := f.run(t, f.now, `
r = review.reel(project.program.render(), project.sound("long-signal").audio, before_ms=19, after_ms=28)
report(r)
listen(r, label="Trimmed archive sound")
`)
		receipt := f.readRun(t, result, "Trimmed archive sound")
		var view recurringReelView
		requireOK(t, json.Unmarshal(workingPreviewReports(t, result, 1)[0], &view))
		assertListenStereo(t, f.export(t, receipt.Audio[0].Handle), assertFallback(t, view))
	})
}

type recurringReelFixture struct {
	stagePerformanceFixture
	master, manifest, sample, sampleDigest string
	masterWAV                              []byte
	pcm, signal                            []int16
}

func newRecurringReelFixture(t *testing.T) recurringReelFixture {
	t.Helper()
	signal := recurringSignal(14, recurringSampleMS)
	opening := make([]int16, 2*recurringFirstMS*reelFramesPerMS)
	radio := make([]int16, 2*recurringSecondMS*reelFramesPerMS)
	// Follow each artificial utterance with a quiet section around the signal.
	for _, take := range []struct {
		pcm   []int16
		spans []analysisSpan
	}{
		{opening, []analysisSpan{{85, 260}, {507, 590}, {650, 825}}},
		{radio, []analysisSpan{{120, 349}, {447, 600}, {678, 750}, {858, 1020}}},
	} {
		speech := make([]int16, len(take.pcm)/2)
		for _, span := range take.spans {
			addSpeechLikeIsland(speech, span, 3100)
		}
		for frame, sample := range speech {
			take.pcm[2*frame], take.pcm[2*frame+1] = sample, sample/3
		}
	}
	copy(radio[2*recurringEmbeddedMS*reelFramesPerMS:], signal)
	first := newImmutableClipFixture(t, reelRate, 2, opening)
	doc := showBookScene(t, first.current, "scene:01").sceneDocument
	doc.Title, doc.Location = "Signal over the radio", "radio booth"
	first.current = writeBookScene(t, first.current, "radio", doc)
	first.current, _ = importRecording(t, first.current, programWAV(t, radio), "radio", "performance", "radio-reading")
	host := stagePerformanceFixture{immutableClipFixture: first}
	host.commit(t, "extract-radio-signal", fmt.Sprintf(`
take = project.scene("radio").take("performance").audio
project.add_sound("signal", take.clip(%d, %d))
scene = project.scene("01")
scene.place(project.sound("signal").audio, id="foyer", at_ms=%d, anchor="timeline",
            gain_db=-4, pan=0.5, acoustics={"reflections": [{"delay_ms": %d, "gain_db": -6, "pan": -1}]})
`, recurringEmbeddedMS, recurringEmbeddedMS+recurringSampleMS, recurringFoyerMS, recurringEchoMS))

	check := host.call(t, "program", "--check")
	assertLedgerSuccess(t, check, host.current)
	var baseline programManifest
	requireOK(t, json.Unmarshal(check.body, &baseline))
	if len(baseline.Chapters) != 2 || baseline.Chapters[0].Scene != "scene:01" || baseline.Chapters[1].Scene != "scene:radio" {
		t.Fatalf("expected two source chapters, got %+v", baseline.Chapters)
	}
	host.commit(t, "arrange-signal-program", assemblyDraft+fmt.Sprintf(`
edit["gap_ms"] = 61
edit["gap_before_ms"] = {"01": %d}
edit["dry_pins"] = {"01": %q, "radio": %q}
edit["placements"] = [
    {"id": "archive", "sound_id": "signal", "chapter": "radio", "offset_ms": %d, "gain_db": -3, "pan": -0.55},
]
p.set_edit(edit)
`, recurringLeadMS, baseline.Chapters[0].DryDigest, baseline.Chapters[1].DryDigest, recurringArchiveMS))

	sample := filepath.Join(t.TempDir(), "renamed-extraction.wav")
	assertLedgerSuccess(t, host.call(t, "export", "sound:signal", sample), host.current)
	sampleWAV, err := os.ReadFile(sample)
	requireOK(t, err)
	assertListenStereo(t, sampleWAV, signal)
	master, manifest, masterWAV := recurringProgramFiles(t, host)
	_, _, pcm := readListenWAV(t, masterWAV)
	if want := (recurringChapterMS + recurringSecondMS) * reelFramesPerMS; len(pcm)/2 != want {
		t.Fatalf("master has %d frames, expected %d", len(pcm)/2, want)
	}
	t.Chdir(t.TempDir())
	return recurringReelFixture{host, master, manifest, sample, voiceSampleDigest(sampleWAV), masterWAV, pcm, signal}
}

func recurringSignal(seed int64, ms int) []int16 {
	random := rand.New(rand.NewSource(seed))
	pcm := make([]int16, 2*ms*reelFramesPerMS)
	for frame := range len(pcm) / 2 {
		sample := int16(2 * (random.Intn(12001) - 6000))
		pcm[2*frame], pcm[2*frame+1] = sample, sample/2
	}
	return pcm
}

func recurringProgramFiles(t *testing.T, host stagePerformanceFixture) (master, manifest string, wav []byte) {
	t.Helper()
	result := host.call(t, "render", "program")
	assertLedgerSuccess(t, result, host.current)
	manifestBody := editorialField[json.RawMessage](t, result.body, "manifest")
	ref := editorialField[string](t, result.body, "ref")
	dir := t.TempDir()
	master, manifest = filepath.Join(dir, "master.wav"), filepath.Join(dir, "program.json")
	assertLedgerSuccess(t, host.call(t, "export", ref, master), host.current)
	requireOK(t, os.WriteFile(manifest, manifestBody, 0o600))
	wav, err := os.ReadFile(master)
	requireOK(t, err)
	if digest := voiceSampleDigest(wav); digest != editorialField[string](t, manifestBody, "digest") {
		t.Fatalf("program fixture master digest %s disagrees with the exported manifest", digest)
	}
	return master, manifest, wav
}

func (f recurringReelFixture) reel(t *testing.T, options ...string) commandResult {
	t.Helper()
	return runRecordingCommand(t, append([]string{"reel", f.master, f.sample}, options...)...)
}

func (f recurringReelFixture) changeChapterBounds(t *testing.T, start, end int) string {
	t.Helper()
	data, err := os.ReadFile(f.manifest)
	requireOK(t, err)
	var manifest map[string]json.RawMessage
	requireOK(t, json.Unmarshal(data, &manifest))
	var chapters []map[string]json.RawMessage
	requireOK(t, json.Unmarshal(manifest["chapters"], &chapters))
	chapters[0]["start_frame"] = json.RawMessage(fmt.Sprint(start))
	chapters[0]["end_frame"] = json.RawMessage(fmt.Sprint(end))
	manifest["chapters"], err = json.Marshal(chapters)
	requireOK(t, err)
	data, err = json.Marshal(manifest)
	requireOK(t, err)
	path := filepath.Join(t.TempDir(), "program.json")
	requireOK(t, os.WriteFile(path, data, 0o600))
	return path
}

func readRecurringReel(t *testing.T, result commandResult) recurringReelView {
	t.Helper()
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("recurring reel failed with status %d and %s", result.status, result.body)
	}
	var view recurringReelView
	requireOK(t, json.Unmarshal(result.body, &view))
	return view
}

func assertRecurringPlacement(t *testing.T, hit recurringHit, digest, scene string, localMS, chapterMS, tailMS int, gain, pan float64) {
	t.Helper()
	start := (localMS + chapterMS) * reelFramesPerMS
	if hit.Method != "manifest" || hit.Scene != scene || hit.DryDigest != digest ||
		hit.SceneStart != localMS*reelFramesPerMS || hit.Start != start ||
		hit.DirectEnd != start+recurringSampleMS*reelFramesPerMS ||
		hit.End != start+(recurringSampleMS+tailMS)*reelFramesPerMS ||
		(hit.Uncertain != nil && *hit.Uncertain) {
		t.Fatalf("wrong verified placement identity or bounds for %s at %d ms: %+v", scene, localMS, hit)
	}
	if hit.Treatment.GainDB == nil || *hit.Treatment.GainDB != gain ||
		hit.Treatment.Pan == nil || *hit.Treatment.Pan != pan {
		t.Errorf("wrong treatment for %s: %+v", hit.Placement, hit.Treatment)
	}
}

func assertRecurringExcerpt(t *testing.T, view recurringReelView, i int, digest string, start, end int) {
	t.Helper()
	if len(view.Index) <= i {
		t.Fatalf("index missing excerpt %d: %+v", i, view.Index)
	}
	entry := view.Index[i]
	reelStart := 0
	if i > 0 {
		reelStart = view.Index[i-1].ReelEndFrame + reelGapFrames
	}
	if strings.TrimSpace(entry.Label) == "" || entry.SourceDigest != digest || entry.SourceSampleRate != reelRate ||
		entry.SourceStartFrame != start || entry.SourceEndFrame != end ||
		entry.ReelStartFrame != reelStart || entry.ReelEndFrame != reelStart+end-start {
		t.Errorf("index %d = %+v, want labeled %s source range [%d, %d) and reel range [%d, %d)",
			i, entry, digest, start, end, reelStart, reelStart+end-start)
	}
}

func assertMergedRecurringHits(t *testing.T, f recurringReelFixture, view recurringReelView) []int16 {
	t.Helper()
	if len(view.Occurrences) != 3 || len(view.Index) != 3 {
		t.Fatalf("want exactly two placements and one embedded hit, got %+v and %d excerpts", view.Occurrences, len(view.Index))
	}
	first, embedded, last := view.Occurrences[0], view.Occurrences[1], view.Occurrences[2]
	if first.Placement != "foyer" || last.Placement != "archive" {
		t.Fatalf("expected known placements on either side of the embedded hit, got %+v", view.Occurrences)
	}
	assertRecurringPlacement(t, first, f.sampleDigest, "scene:01", recurringFoyerMS, recurringLeadMS, recurringEchoMS, -4, 0.5)
	assertRecurringPlacement(t, last, f.sampleDigest, "scene:radio", recurringArchiveMS, recurringChapterMS, 0, -3, -0.55)
	embeddedStart := (recurringChapterMS + recurringEmbeddedMS) * reelFramesPerMS
	if embedded.Method != "similarity" || embedded.Scene != "scene:radio" || embedded.Placement != "" || embedded.Uncertain == nil ||
		embedded.Start != embeddedStart || embedded.SceneStart != recurringEmbeddedMS*reelFramesPerMS ||
		embedded.End != embeddedStart+recurringSampleMS*reelFramesPerMS {
		t.Fatalf("expected an approximate embedded hit in the second chapter, got %+v", embedded)
	}

	var pcm []int16
	var index []batchIndexEntry
	labels := make(map[string]bool)
	for i, hit := range view.Occurrences {
		start, end := hit.Start-recurringBeforeMS*reelFramesPerMS, hit.End+recurringAfterMS*reelFramesPerMS
		assertRecurringExcerpt(t, view, i, voiceSampleDigest(f.masterWAV), start, end)
		label := view.Index[i].Label
		if labels[label] {
			t.Errorf("excerpt %d reused the label %q", i, label)
		}
		labels[label] = true
		pcm, index = appendStereoReelClip(pcm, index, "", "", f.pcm, start, end)
	}
	return pcm
}

func readRecurringExport(t *testing.T, destination, path string) []byte {
	t.Helper()
	if path == "" {
		t.Fatal("reel export must identify its WAV path")
	}
	rel, err := filepath.Rel(destination, path)
	requireOK(t, err)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("exported WAV %q is outside requested directory %q", path, destination)
	}
	wav, err := os.ReadFile(path)
	requireOK(t, err)
	return wav
}

func assertRecurringMatchedLevels(t *testing.T, view recurringReelView, dry, matched []int16) {
	t.Helper()
	peaks := make([]float64, 0, len(view.Index))
	priorEnd := 0
	for _, entry := range view.Index {
		if entry.GainDB == nil || math.IsNaN(*entry.GainDB) || math.IsInf(*entry.GainDB, 0) {
			t.Fatalf("missing finite gain for %q: %+v", entry.Label, entry)
		}
		start, end := 2*entry.ReelStartFrame, 2*entry.ReelEndFrame
		if start < priorEnd || end <= start || end > len(matched) || len(dry) != len(matched) {
			t.Fatalf("invalid matched clip coordinates: %+v", entry)
		}
		for _, sample := range matched[priorEnd:start] {
			if sample != 0 {
				t.Fatal("level matching added signal between clips")
			}
		}
		gain := math.Pow(10, *entry.GainDB/20)
		for i := start; i < end; i++ {
			want := float64(dry[i]) * gain
			if want < -32769 || want > 32768 || math.Abs(float64(matched[i])-want) > 1.1 {
				t.Fatalf("reported gain %.4f dB changed balance or caused overload at sample %d: got %d, want %.2f",
					*entry.GainDB, i, matched[i], want)
			}
		}
		peaks = append(peaks, programPeak(matched[start:end]))
		priorEnd = end
	}
	if peaks[0] <= 0 || math.Abs(20*math.Log10(peaks[0]/peaks[1])) > 0.1 {
		t.Errorf("level-matched peaks should agree to 0.1 dB, got %v", peaks)
	}
}

func assertHostedRecurringComparison(t *testing.T, f recurringReelFixture, script string, before, after [2]int) {
	t.Helper()
	result := f.run(t, f.now, script+fmt.Sprintf(`
report(r)
report(review.probe(before)["digest"])
report(review.probe(after)["digest"])
listen(r, label="Comparison")
listen(before.clip(%d, %d), label="Before")
listen(after.clip(%d, %d), label="After")
`, before[0], before[1], after[0], after[1]))
	receipt := f.readRun(t, result, "Comparison", "Before", "After")
	reports := workingPreviewReports(t, result, 3)
	var view recurringReelView
	requireOK(t, json.Unmarshal(reports[0], &view))
	if len(view.Index) != 2 || view.Index[0].Label == view.Index[1].Label {
		t.Fatalf("expected two independently labeled before and after clips, got %+v", view.Index)
	}
	var pcm []int16
	var index []batchIndexEntry
	for i, span := range [][2]int{before, after} {
		var digest string
		requireOK(t, json.Unmarshal(reports[i+1], &digest))
		assertRecurringExcerpt(t, view, i, digest, span[0]*reelFramesPerMS, span[1]*reelFramesPerMS)
		clip := f.samples(t, receipt.Audio[i+1].Handle, (span[1]-span[0])*reelFramesPerMS)
		pcm, index = appendStereoReelClip(pcm, index, "", "", clip, 0, len(clip)/2)
	}
	assertListenStereo(t, f.export(t, receipt.Audio[0].Handle), pcm)
}
