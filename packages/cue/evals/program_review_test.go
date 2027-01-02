package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type programOccurrence struct {
	Scene       string
	SceneMS     int `json:"scene_ms"`
	AtMS        int `json:"at_ms"`
	Method      string
	Approximate bool
	Score       *float64
	Treatment   struct {
		GainDB float64 `json:"gain_db"`
		Pan    float64
	}
}

const reportProgramOccurrences = `report([{"scene": h.scene.id, "scene_ms": h.scene_ms, "at_ms": h.at_ms,
         "method": h.method, "approximate": h.approximate, "score": h.score, "treatment": h.treatment} for h in hits])
`

func Test_CUE_539_ExactOccurrencesKeepBothClocksTreatmentAndHistoricalSamples(t *testing.T) {
	root := recordedProgram(t, 2)
	layeredSound(t, root, "chime", 60, layeredStereo(2200, 1800))
	const layout = programScript + `sound = project.sound("chime")
program.set_default_gap(80)
project.scene("07").place(sound.audio, id="opening", at_ms=90)
program.place(sound.audio, id="anchored", before=project.scene("08"), offset_ms=20, gain_db=-6, pan=-1)
project.scene("08").place(sound.audio, id="closing", at_ms=120, gain_db=-3, pan=1)
`
	const inspect = `hits = review.occurrences(a, project.sound("chime"))
` + reportProgramOccurrences + `listen(hits[1].excerpt(before_ms=10, after_ms=15, tail=True))
`
	staged := passageReports(t, root, layout+"a = program.render()\n"+inspect)
	assertHits := func(hits []programOccurrence) {
		t.Helper()
		if len(hits) != 3 {
			t.Fatalf("expected three known placements, got %+v", hits)
		}
		for i, want := range []struct {
			scene                    string
			sceneMS, atMS, gain, pan int
		}{
			{"07", 90, 90, 0, 0},
			{"08", 20, 500, -6, -1},
			{"08", 120, 600, -3, 1},
		} {
			hit := hits[i]
			if strings.TrimPrefix(hit.Scene, "scene:") != want.scene || hit.SceneMS != want.sceneMS || hit.AtMS != want.atMS ||
				hit.Approximate || hit.Method != "placement" || hit.Treatment.GainDB != float64(want.gain) || hit.Treatment.Pan != float64(want.pan) {
				t.Errorf("occurrence %d = %+v, want %+v as an exact placement", i, hit, want)
			}
		}
	}
	excerpt := func(output runPreview) listeningWAV {
		t.Helper()
		if len(output.Audio) != 1 {
			t.Fatalf("expected one contextual excerpt, got %s", output.Audio)
		}
		var entry listeningAudio
		requireOK(t, json.Unmarshal(output.Audio[0], &entry))
		assertListeningEntry(t, entry, clipRange(490, 575), "")
		return listenInStereo(t, root, entry)
	}
	assertHits(passageReport[[]programOccurrence](t, staged, 0))
	before := excerpt(staged)
	assertWAVShape(t, before, 48000, 2, 85*48)
	assertMixFrame(t, before, 5, 2000, 1200)
	assertMixFrame(t, before, 15, 2000+2200*math.Pow(10, -6.0/20), 1200)
	assertMixFrame(t, before, 80, 2000, 1200)

	applied := applyAt(t, root, previewTime, onlyChange(t, staged).ID, "Commit the three treated cue occurrences")
	receiptOf(t, applied)
	commitIntake(t, root, programScript+`program.set_gap(before="08", ms=140)
program.placement("anchored").set_gain(-9)
project.scene("08").placement("closing").set_position(at_ms=200)`, "Move and change the treatment of later occurrences")
	current := passageReports(t, root, "a = "+programMix+"\nhits = review.occurrences(a, project.sound(\"chime\"))\n"+reportProgramOccurrences)
	hits := passageReport[[]programOccurrence](t, current, 0)
	if len(hits) != 3 || hits[1].AtMS != 560 || hits[1].Treatment.GainDB != -9 || hits[2].AtMS != 740 || hits[2].SceneMS != 200 {
		t.Errorf("current occurrence positions and treatment must reflect the arrangement, got %+v", hits)
	}
	history := passageReports(t, root, fmt.Sprintf("a = project.program.at(%q).render()\n", applied.Revision)+inspect)
	assertHits(passageReport[[]programOccurrence](t, history, 0))
	assertSamples(t, excerpt(history).PCM, before.PCM)
}

func Test_CUE_540_EmbeddedMatchesAreOrderedScoredAndDeduplicatedThroughTheTail(t *testing.T) {
	const patternMS = 120
	pattern := func(frame, _ int) int16 {
		block := min(frame/(48*20), 5)
		return passageTone(frame, [6]int{530, 920, 660, 1170, 780, 1020}[block], [6]int{2400, 8400, 5300, 9200, 6900, 2900}[block])
	}
	root := layeredFixture(t, "", 1400, func(frame, channel int) int16 {
		for i, start := range []int{180, 1000} {
			if relative := frame - start*48; relative >= 0 && relative < patternMS*48 {
				return pattern(relative, channel)/2 + passageTone(frame, 201+20*i, 50)
			}
		}
		return passageTone(frame, 113, 100)
	})
	layeredSound(t, root, "signal", patternMS, pattern)
	commitIntake(t, root, editScene+`sound = project.sound("signal")
treated = sound.audio.reflections([{"delay_ms":150, "gain_db":-3, "pan":0}])
scene.place(treated, id="scheduled", at_ms=500)`, "Place a signal with a distinct delayed return")
	result := passageReports(t, root, `a = project.program.render()
sound = project.sound("signal")
hits = review.occurrences(a, sound)
`+reportProgramOccurrences+`hits = review.occurrences(a, sound, include_embedded=True)
`+reportProgramOccurrences+`listen(hits[1].excerpt(tail=False))
listen(hits[1].excerpt(tail=True))`)
	exact := passageReport[[]programOccurrence](t, result, 0)
	if len(exact) != 1 || exact[0].AtMS != 500 || exact[0].Approximate || exact[0].Method != "placement" {
		t.Fatalf("without matching there must be one precise scheduled occurrence, got %+v", exact)
	}
	hits := passageReport[[]programOccurrence](t, result, 1)
	if len(hits) != 3 || hits[1].AtMS != 500 || hits[1].Approximate {
		t.Fatalf("expected an approximate hit on each side of the exact placement and no duplicate for its signal or delayed return, got %+v", hits)
	}
	for _, want := range []struct{ index, at int }{{0, 180}, {2, 1000}} {
		hit := hits[want.index]
		if absPassageMS(hit.AtMS-want.at) > 35 || hit.SceneMS != hit.AtMS ||
			strings.TrimPrefix(hit.Scene, "scene:") != "07" || !hit.Approximate || hit.Method == exact[0].Method ||
			hit.Score == nil || *hit.Score <= 0 || math.IsNaN(*hit.Score) || math.IsInf(*hit.Score, 0) {
			t.Errorf("embedded occurrence near %d ms must be approximate and scored, got %+v", want.at, hit)
		}
	}
	if len(result.Audio) != 2 {
		t.Fatalf("expected excerpts with and without the delayed tail, got %s", result.Audio)
	}
	var dry, withTail listeningAudio
	requireOK(t, json.Unmarshal(result.Audio[0], &dry))
	requireOK(t, json.Unmarshal(result.Audio[1], &withTail))
	if dry.span() != clipRange(500, 620) || withTail.span() != clipRange(500, 770) {
		t.Fatalf("known placement excerpt ranges with tail disabled and enabled = %+v and %+v", dry.span(), withTail.span())
	}
	dryWAV, tailWAV := listenInStereo(t, root, dry), listenInStereo(t, root, withTail)
	assertSamples(t, tailWAV.PCM[:len(dryWAV.PCM)], dryWAV.PCM)
	peak := slices.Max(tailWAV.PCM[150*96:])
	if peak < 1000 {
		t.Errorf("the delayed return must remain audible in the exact hit's tail, got peak %d", peak)
	}
}

func Test_CUE_539_CompareSoundRecipePlaysTheKnownOccurrences(t *testing.T) {
	root := recordedProgram(t, 2)
	layeredSound(t, root, "chime", 60, layeredStereo(1800, 2250))
	commitIntake(t, root, programScript+`sound = project.sound("chime").audio
project.scene("07").place(sound, id="early", at_ms=40)
program.place(sound, id="late", before=project.scene("08"), offset_ms=180)`, "Place the same signal in two chapters")
	full := scriptEditWAV(t, root, programMix)
	result := callScript(t, root, "", previewTime, "", "run", "@builtin/compare-sound", "--arg", "sound=chime")
	output := decodePreview(t, result)
	if len(output.Audio) != 1 || len(output.Changes) != 0 {
		t.Fatalf("the built-in comparison must play a reel without saving a change, got %s", result.body)
	}
	var reel listeningAudio
	requireOK(t, json.Unmarshal(output.Audio[0], &reel))
	if len(reel.Segments) != 2 {
		t.Fatalf("the reel must contain both known occurrences, got %+v", reel.Segments)
	}
	wav := listenInStereo(t, root, reel)
	for i, at := range []int{40, 580} {
		segment := reel.Segments[i]
		if segment.Source.StartFrame > at*48 || segment.Source.EndFrame < (at+60)*48 {
			t.Errorf("comparison segment %d must include the occurrence at %d ms, got %+v", i, at, segment)
		}
		assertSamples(t, wav.PCM[segment.Reel.StartFrame*2:segment.Reel.EndFrame*2], full.PCM[segment.Source.StartFrame*2:segment.Source.EndFrame*2])
	}
}

func Test_CUE_542_TenSecondsDecodeOnlyAudibleSceneAndSoundRanges(t *testing.T) {
	root := programFixture(t, 4)
	for i, ms := range []int{11000, 3900, 1700, 1500} {
		programRecording(t, root, fmt.Sprintf("%02d", 7+i), ms, func(frame, channel int) int16 {
			return int16(800*(i+1) + frame%217 + 100*channel)
		})
	}
	layeredSound(t, root, "accent", 120, layeredStereo(2100, -1800))
	layeredSound(t, root, "straddle", 120, layeredStereo(2700, -2800))
	layeredSound(t, root, "distant", 120, layeredStereo(3100, -3500))
	commitIntake(t, root, programScript+`sound = project.sound("accent").audio
program.set_default_gap(500)
program.place(project.sound("straddle").audio, id="straddles", at_ms=6950)
program.place(sound, id="inside", at_ms=11600)
program.place(project.sound("distant").audio, id="outside", at_ms=18300)`, "Build a program with partly audible and inaudible inputs")
	const from, to, total = 7000, 17000, 19600
	const wantDecoded = (4000 + 3900 + 1100 + 70 + 120) * 48
	// Check the short window first, before a whole-program listen can populate a cache.
	listenWindow := func() []int16 {
		t.Helper()
		config := fmt.Sprintf(`{"audio_frames":%d}`, 10_000*48)
		if effective := readHostLimits(t, root, config)["audio_frames"]; effective != 10_000*48 {
			t.Fatalf("expected a ten-second decode budget, got %d frames", effective)
		}
		code := fmt.Sprintf("listen(%s.clip(%d,%d))", programMix, from, to)
		result := callWithAudioStats(t, root, config, "run", "-e", code)
		assertAudioWork(t, result, audioWork{DecodedFrames: wantDecoded})
		output := decodePreview(t, result)
		if len(output.Audio) != 1 || len(output.Changes) != 0 {
			t.Fatalf("a short playback must return just its one audio entry, got %s", result.body)
		}
		var entry listeningAudio
		requireOK(t, json.Unmarshal(output.Audio[0], &entry))
		assertListeningEntry(t, entry, clipRange(from, to), "")
		var pcm []int16
		for start := from; start < to; start += 2500 {
			end := min(start+2500, to)
			page := listenAt(t, root, previewTime, entry.ID, "--stereo", "--start", strconv.Itoa(start), "--end", strconv.Itoa(end))
			assertListeningEntry(t, page.Audio, clipRange(start, end), "")
			wav := playbackWAV(t, page.Audio)
			assertWAVShape(t, wav, 48000, 2, (end-start)*48)
			pcm = append(pcm, wav.PCM...)
		}
		return pcm
	}
	first := listenWindow()
	full := completeMixStereo(t, root, oneListeningEntry(t, root, "listen("+programMix+")"), total*48)
	assertSamples(t, first, full.PCM[from*96:to*96])

	commitIntake(t, root, programScript+`program.place(project.sound("distant").audio, id="hours-later", at_ms=7200000)`, "Extend the program by two hours past the audition")
	if got := evalAt[int](t, root, previewTime, programMix+".frames"); got != (7200000+120)*48 {
		t.Fatalf("late placement must extend the program to two hours, got %d frames", got)
	}
	assertSamples(t, listenWindow(), first)
}

func assertProgramCoverage(t *testing.T, root, status string, covered, total int, gap *listeningRange) {
	t.Helper()
	assertProgramCoverageFrames(t, root, status, covered*48, total*48, gap)
}

func assertProgramCoverageFrames(t *testing.T, root, status string, covered, total int, gap *listeningRange) {
	t.Helper()
	for _, expression := range []string{"project.program.listening", "project.status()"} {
		output := evalAt[json.RawMessage](t, root, previewTime, expression)
		found := false
		for _, row := range coverageEntries(output) {
			if row.Stage != "program" {
				continue
			}
			found = true
			if row.Status != status || row.CoveredFrames != covered || row.TotalFrames != total {
				t.Errorf("%s coverage = %+v, want %s, %d of %d frames", expression, row, status, covered, total)
			}
			if gap == nil && row.FirstUnheard != nil || gap != nil && (row.FirstUnheard == nil || *row.FirstUnheard != *gap) {
				t.Errorf("%s first unheard = %+v, want %+v", expression, row.FirstUnheard, gap)
			}
		}
		if !found {
			t.Errorf("%s must include program coverage, got %s", expression, output)
		}
	}
}

func Test_CUE_544_CoverageFollowsIdenticalScenesAndSurvivingProgramAudio(t *testing.T) {
	root := programFixture(t, 2)
	for i, id := range []string{"07", "08"} {
		programRecording(t, root, id, 400, func(frame, channel int) int16 {
			return int16(900 + i*2500 + frame/10 + frame%29 + 180*channel)
		})
	}
	layeredSound(t, root, "accent", 30, layeredStereo(1000, -1900))
	original := scriptEditWAV(t, root, programMix)
	firstScene := listenAt(t, root, previewTime, "scene:07", "--stereo")
	assertSamples(t, playbackWAV(t, firstScene.Audio).PCM, original.PCM[:400*96])
	attestHeard(t, root, previewTime, firstScene.Audio.ID, "Heard the first scene by itself")
	assertProgramCoverage(t, root, "partial", 400, 800, newRange(400, 800))

	secondWindow := oneListeningEntry(t, root, "listen("+programMix+".clip(400, 800))")
	secondScene := listenAt(t, root, previewTime, "scene:08", "--stereo")
	assertSamples(t, listenInStereo(t, root, secondWindow).PCM, playbackWAV(t, secondScene.Audio).PCM)
	attestHeard(t, root, previewTime, secondWindow.ID, "Heard the second scene in the committed program")
	mix := evalAt[json.RawMessage](t, root, previewTime, `project.scene("08").listening`)
	var ref string
	for _, row := range coverageEntries(mix) {
		if row.Stage == "mix" {
			ref = row.Ref
		}
	}
	if ref == "" {
		t.Fatalf("the second scene must expose its mix coverage, got %s", mix)
	}
	assertCoverage(t, root, "08", ref, "mix", "complete", 400*48, 400*48, nil)
	assertProgramCoverage(t, root, "complete", 800, 800, nil)

	_, entries, changes := listenScript(t, root, programScript+`program.set_order(["08", "07"])
program.set_gap(before="07", ms=50)
program.place(project.sound("accent").audio, id="new", before=project.scene("07"), offset_ms=100)
listen(program.render())`)
	if len(entries) != 1 || len(changes) != 1 {
		t.Fatalf("expected one changed arrangement and its preview, got %+v and %+v", changes, entries)
	}
	attestHeard(t, root, previewTime, entries[0].ID, "Heard the proposed arrangement before it was applied")
	receiptOf(t, applyAt(t, root, previewTime, changes[0].ID, "Move both scenes and add a gap and accent"))
	current := scriptEditWAV(t, root, programMix)
	for _, span := range [][3]int{{0, 400, 400}, {450, 550, 0}, {580, 850, 130}} {
		start, end, old := span[0], span[1], span[2]
		assertSamples(t, current.PCM[start*96:end*96], original.PCM[old*96:(old+end-start)*96])
	}
	assertProgramCoverage(t, root, "partial", 770, 850, newRange(400, 450))
	for _, span := range [][2]int{{400, 450}, {550, 580}} {
		code := fmt.Sprintf("listen(%s.clip(%d, %d))", programMix, span[0], span[1])
		entry := oneListeningEntry(t, root, code)
		attestHeard(t, root, previewTime, entry.ID, "Heard the new sound in the committed arrangement")
		if span[0] == 400 {
			assertProgramCoverage(t, root, "partial", 820, 850, newRange(550, 580))
		}
	}
	assertProgramCoverage(t, root, "complete", 850, 850, nil)
}

func newRange(start, end int) *listeningRange {
	span := clipRange(start, end)
	return &span
}
