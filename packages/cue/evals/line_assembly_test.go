package evals_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const lineAssemblyRate = 24000

type assemblyLine struct {
	Speaker     string  `json:"speaker"`
	Text        string  `json:"text"`
	Take        string  `json:"take"`
	TrimHeadMS  int     `json:"trim_head_ms"`
	TrimTailMS  int     `json:"trim_tail_ms"`
	GapMS       int     `json:"gap_ms"`
	CrossfadeMS int     `json:"crossfade_ms"`
	GainDB      float64 `json:"gain_db"`
}

type assemblyPlan struct {
	Draft bool           `json:"draft"`
	Lines []assemblyLine `json:"lines"`
}

type checkedAssemblyLine struct {
	SourceDigest string `json:"source_digest"`
	SourceRate   int    `json:"source_sample_rate"`
	SourceStart  int    `json:"source_start_frame"`
	SourceEnd    int    `json:"source_end_frame"`
	OutputStart  *int   `json:"output_start_frame"`
	OutputEnd    int    `json:"output_end_frame"`
}

type assemblyCheck struct {
	Draft      *bool                 `json:"draft"`
	SampleRate int                   `json:"sample_rate"`
	DurationMS int                   `json:"duration_ms"`
	Peak       *float64              `json:"peak"`
	Lines      []checkedAssemblyLine `json:"lines"`
}

func Test_CUE_089_CheckMeasuresMixedTakesFromThePlanDirectory(t *testing.T) {
	relay, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	root := t.TempDir()
	t.Chdir(root)
	requireOK(t, os.MkdirAll("reading/takes", 0o755))
	plan := assemblyPlan{Lines: []assemblyLine{
		{Speaker: "Narrator", Text: "The lamps faded.", Take: "takes/z.wav", TrimHeadMS: 10, TrimTailMS: 10},
		{Speaker: "Iris", Text: "Wait here.", Take: "takes/b.wav", TrimHeadMS: 15, TrimTailMS: 5, GapMS: 15},
		{Speaker: "Iris", Text: "Listen.", Take: "takes/c.mp3", TrimHeadMS: 48, TrimTailMS: 2800, CrossfadeMS: 12, GainDB: -24},
		{Speaker: "Narrator", Text: "The room fell silent.", Take: "takes/a.mp3", TrimHeadMS: 6, TrimTailMS: 10, GapMS: 5},
	}}
	type measuredLine struct {
		data                               []byte
		sourceRate, sourceStart, sourceEnd int
		outputStart, outputEnd             int
	}
	takes := []measuredLine{
		{pcm16WAV(32000, 1, assemblySamples(3201, 8192)), 32000, 320, 2881, 0, 1921},
		{pcm16WAV(24000, 2, assemblySamples(2400, -12000, -4000)), 24000, 360, 2280, 2281, 4201},
		{relay, 48000, 2304, 11904, 3913, 8713},
		{bytes.Repeat(silentMP3Frame(true), 4), 48000, 288, 4128, 8833, 10753},
	}
	for i, take := range takes {
		requireOK(t, os.WriteFile(filepath.Join("reading", plan.Lines[i].Take), take.data, 0o644))
	}
	requireOK(t, os.Mkdir("takes", 0o755))
	requireOK(t, os.WriteFile(plan.Lines[0].Take, []byte("invalid caller-relative competitor"), 0o644))
	const planPath = "reading/lines.json"
	writeAssemblyPlan(t, planPath, plan)
	before := snapshotTree(t, root)

	checkResult := runCommand(t, "check", "--lines", planPath)
	assertTree(t, root, before)
	check := readAssemblyCheck(t, checkResult, false)
	if check.SampleRate != lineAssemblyRate || check.DurationMS != 449 || len(check.Lines) != len(takes) {
		t.Fatalf("expected four lines spanning 449 ms on the 24 kHz output clock, got %+v", check)
	}
	if check.Peak == nil || math.Abs(*check.Peak-0.25) > 0.005 {
		t.Errorf("check must report the mixed peak near 0.25, got %s", checkResult.body)
	}
	for i, want := range takes {
		got := check.Lines[i]
		digest := fmt.Sprintf("%x", sha256.Sum256(want.data))
		if got.SourceDigest != digest || got.SourceRate != want.sourceRate || got.SourceStart != want.sourceStart || got.SourceEnd != want.sourceEnd {
			t.Errorf("line %d must identify %s at %d Hz and source frames [%d, %d), got %+v", i+1, digest, want.sourceRate, want.sourceStart, want.sourceEnd, got)
		}
		if got.OutputStart == nil || *got.OutputStart != want.outputStart || got.OutputEnd != want.outputEnd {
			t.Errorf("line %d must occupy output frames [%d, %d), got %+v", i+1, want.outputStart, want.outputEnd, got)
		}
	}
}

func Test_CUE_089_CheckRejectsMissingAndInvalidEdits(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	wav := pcm16WAV(24000, 1, assemblySamples(2400, 4096))
	requireOK(t, os.WriteFile("first.wav", wav, 0o644))
	requireOK(t, os.WriteFile("available.wav", wav, 0o644))
	for _, tc := range []struct {
		name string
		line assemblyLine
		code string
	}{
		{"missing take", assemblyLine{Take: "missing.wav"}, "LINE_TAKES_MISSING"},
		{"entire line trimmed", assemblyLine{Take: "available.wav", TrimHeadMS: 45, TrimTailMS: 55}, "INVALID_LINE_PLAN"},
		{"gap and crossfade at one join", assemblyLine{Take: "available.wav", GapMS: 5, CrossfadeMS: 7}, "INVALID_LINE_PLAN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.line.Speaker, tc.line.Text = "Iris", "Keep a light on."
			plan := assemblyPlan{Lines: []assemblyLine{
				{Speaker: "Narrator", Text: "Iris stepped back.", Take: "first.wav"},
				tc.line,
			}}
			writeAssemblyPlan(t, "lines.json", plan)
			before := snapshotTree(t, root)
			result := runCommand(t, "check", "--lines", "lines.json")
			assertTree(t, root, before)
			assertAssemblyFailure(t, result, tc.code)
		})
	}
}

func Test_CUE_090_RenderUsesTheCheckedOrderAndGains(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	first := slices.Concat(assemblySamples(240, 24576), assemblySamples(1920, 8192), assemblySamples(240, 24576))
	requireOK(t, os.WriteFile("z.wav", pcm16WAV(24000, 1, first), 0o644))
	requireOK(t, os.WriteFile("b.wav", pcm16WAV(24000, 2, assemblySamples(1680, -12000, -4000)), 0o644))
	requireOK(t, os.WriteFile("a.wav", pcm16WAV(24000, 1, assemblySamples(1920, -4096)), 0o644))
	doubleDB := 20 * math.Log10(2)
	writeAssemblyPlan(t, "lines.json", assemblyPlan{Lines: []assemblyLine{
		{Speaker: "Narrator", Text: "The door opened.", Take: "z.wav", TrimHeadMS: 10, TrimTailMS: 10, GainDB: doubleDB},
		{Speaker: "Iris", Text: "You're late.", Take: "b.wav", GapMS: 17, GainDB: -doubleDB},
		{Speaker: "Narrator", Text: "She set the lantern down.", Take: "a.wav", CrossfadeMS: 10, GainDB: doubleDB},
	}})
	checkResult := runCommand(t, "check", "--lines", "lines.json")
	before := snapshotTree(t, root)
	const out = "listening copy.wav"
	render := runCommand(t, "render", "--lines", "lines.json", "--out", out)
	assertAssemblySuccess(t, render)
	wav, err := os.ReadFile(out)
	requireOK(t, err)
	rate, channels, pcm := readListenWAV(t, wav)
	if rate != lineAssemblyRate || channels != 1 || len(pcm) != 237*24 {
		t.Fatalf("render = %d Hz, %d channels, %d samples, want 24 kHz mono and 5688 frames", rate, channels, len(pcm))
	}
	for _, sample := range pcm[80*24 : 97*24] {
		if sample != 0 {
			t.Fatalf("17 ms gap contains a nonzero sample %d", sample)
		}
	}
	for _, level := range []struct{ ms, sample, tolerance int }{
		{20, 16384, 1},
		{120, -4000, 1},
		{162, -8621, 50}, // Approximately (-4000 - 8192) / sqrt(2) at the fade midpoint.
		{200, -8192, 1},
	} {
		got := int(pcm[level.ms*24])
		if max(got-level.sample, level.sample-got) > level.tolerance {
			t.Errorf("sample at %d ms = %d, want %d within %d", level.ms, got, level.sample, level.tolerance)
		}
	}
	check := readAssemblyCheck(t, checkResult, false)
	if check.SampleRate != rate || check.DurationMS != len(pcm)*1000/rate || check.Peak == nil ||
		math.Abs(*check.Peak-float64(listenPeak(pcm))/32768) > 1.0/32768 {
		t.Errorf("check did not predict the rendered rate, duration and peak: %s", checkResult.body)
	}
	before[filepath.Join(root, out)] = treeEntry{mode: snapshotTree(t, root)[filepath.Join(root, out)].mode, data: string(wav)}
	assertTree(t, root, before)

	// A finished plan may write only to a fresh destination.
	result := runCommand(t, "render", "--lines", "lines.json", "--out", out)
	assertTree(t, root, before)
	assertAssemblyFailure(t, result, "AUDIO_OUTPUT_EXISTS")
}

func Test_CUE_090_RenderRefusesClippingAndExcessiveCrossfades(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	requireOK(t, os.WriteFile("short.wav", pcm16WAV(24000, 1, assemblySamples(2400, 25000)), 0o644))
	requireOK(t, os.WriteFile("long.wav", pcm16WAV(24000, 1, assemblySamples(3600, 25000)), 0o644))
	requireOK(t, os.WriteFile("existing.wav", []byte("earlier listening copy"), 0o644))
	for _, tc := range []struct {
		name, first, second, code string
		gainDB                    float64
		crossfadeMS               int
	}{
		{"gain overload", "short.wav", "long.wav", "MIX_OVERLOAD", 6, 0},
		{"overlap overload", "short.wav", "long.wav", "MIX_OVERLOAD", 0, 30},
		{"overlap exceeds outgoing side", "short.wav", "long.wav", "INVALID_LINE_PLAN", -6, 101},
		{"overlap exceeds incoming side", "long.wav", "short.wav", "INVALID_LINE_PLAN", -6, 101},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeAssemblyPlan(t, "lines.json", assemblyPlan{Lines: []assemblyLine{
				{Speaker: "Narrator", Text: "The tide turned.", Take: tc.first, GainDB: tc.gainDB},
				{Speaker: "Iris", Text: "We have time.", Take: tc.second, GainDB: tc.gainDB, CrossfadeMS: tc.crossfadeMS},
			}})
			before := snapshotTree(t, root)
			fresh := runCommand(t, "render", "--lines", "lines.json", "--out", "fresh.wav")
			assertTree(t, root, before)
			assertAssemblyFailure(t, fresh, tc.code)

			// Either validation error can lead when both the plan and destination are invalid.
			existing := runCommand(t, "render", "--lines", "lines.json", "--out", "existing.wav")
			assertTree(t, root, before)
			if existing.Error.Code == "AUDIO_OUTPUT_EXISTS" {
				assertAssemblyFailure(t, existing, "AUDIO_OUTPUT_EXISTS")
			} else {
				assertAssemblyFailure(t, existing, tc.code)
			}
		})
	}
}

func Test_CUE_091_PreparedProseRoundTripsThroughDraftAndFinishedPlans(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	const prose = "\r\nDid you hear that?\r\nThe hall went quiet.\r\n \t\r\n\r\n“Wait,” Iris said — then stopped!\r\n\r\n"
	const planPath = "lines.json"
	const out = "finished.wav"
	wantText := []string{"Did you hear that? The hall went quiet.", "“Wait,” Iris said — then stopped!"}
	var body []byte
	var draft assemblyPlan
	for _, text := range []string{strings.ReplaceAll(prose, "\r\n", "\n"), prose} {
		requireOK(t, os.WriteFile("story.txt", []byte(text), 0o644))
		before := snapshotTree(t, root)
		result := runCommand(t, "check", "--lines", "--source", "story.txt")
		assertTree(t, root, before)
		draft = readPreparedAssembly(t, result, wantText)
		body = result.body
	}
	// Save stdout directly so this tests the same format the checker and renderer read.
	requireOK(t, os.WriteFile(planPath, body, 0o644))
	var editable map[string]json.RawMessage
	requireOK(t, json.Unmarshal(body, &editable))

	check := func() commandResult { return runCommand(t, "check", "--lines", planPath) }
	render := func() commandResult { return runCommand(t, "render", "--lines", planPath, "--out", out) }
	missing := func(want ...int) {
		t.Helper()
		before := snapshotTree(t, root)
		result := check()
		assertTree(t, root, before)
		assertAssemblyFailure(t, result, "LINE_TAKES_MISSING")
		var report struct {
			Draft   *bool `json:"draft"`
			Missing []struct {
				Line int    `json:"line"`
				Take string `json:"take"`
			} `json:"missing"`
		}
		requireOK(t, json.Unmarshal(result.body, &report))
		if report.Draft == nil || !*report.Draft || len(report.Missing) != len(want) {
			t.Fatalf("expected draft status and missing takes at lines %v, got %s", want, result.body)
		}
		for i, line := range want {
			if report.Missing[i].Line != line || report.Missing[i].Take != draft.Lines[line-1].Take {
				t.Errorf("missing entry %d must identify line %d and its take, got %+v", i, line, report.Missing[i])
			}
		}
	}

	missing(1, 2)
	before := snapshotTree(t, root)
	result := render()
	assertTree(t, root, before)
	if result.Error.Code == "LINE_TAKES_MISSING" {
		assertAssemblyFailure(t, result, "LINE_TAKES_MISSING")
	} else {
		assertAssemblyFailure(t, result, "LINE_PLAN_DRAFT")
	}

	secondTake := draft.Lines[1].Take
	draft.Lines[1].Take = ""
	writeAssemblyPlan(t, planPath, draft)
	missing(1, 2)
	draft.Lines[1].Take = secondTake
	requireOK(t, os.WriteFile(planPath, body, 0o644))

	wav := pcm16WAV(24000, 1, assemblySamples(1200, 4096))
	for i, line := range draft.Lines {
		requireOK(t, os.MkdirAll(filepath.Dir(line.Take), 0o755))
		data := wav
		if i == 1 {
			data = nil
		}
		requireOK(t, os.WriteFile(line.Take, data, 0o644))
	}
	missing(2)

	editable["draft"] = json.RawMessage("false")
	writeAssemblyPlan(t, planPath, editable)
	before = snapshotTree(t, root)
	result = render()
	assertTree(t, root, before)
	assertAssemblyFailure(t, result, "LINE_TAKES_MISSING")
	requireOK(t, os.WriteFile(planPath, body, 0o644))

	requireOK(t, os.WriteFile(draft.Lines[1].Take, wav, 0o644))
	before = snapshotTree(t, root)
	readyDraft := check()
	assertTree(t, root, before)
	draftCheck := readAssemblyCheck(t, readyDraft, true)
	if len(draftCheck.Lines) != 2 || draftCheck.DurationMS != 100 {
		t.Fatalf("expected both available draft lines to be checked, got %s", readyDraft.body)
	}
	result = render()
	assertTree(t, root, before)
	assertAssemblyFailure(t, result, "LINE_PLAN_DRAFT")

	delete(editable, "draft")
	writeAssemblyPlan(t, planPath, editable)
	before = snapshotTree(t, root)
	result = render()
	assertTree(t, root, before)
	assertAssemblyFailure(t, result, "INVALID_LINE_PLAN")

	editable["draft"] = json.RawMessage("false")
	writeAssemblyPlan(t, planPath, editable)
	before = snapshotTree(t, root)
	finished := readAssemblyCheck(t, check(), false)
	if len(finished.Lines) != len(draftCheck.Lines) || finished.DurationMS != draftCheck.DurationMS {
		t.Fatalf("clearing draft status changed the checked audio, got %+v", finished)
	}
	assertTree(t, root, before)
	assertAssemblySuccess(t, render())
	rendered, err := os.ReadFile(out)
	requireOK(t, err)
	rate, channels, pcm := readListenWAV(t, rendered)
	if rate != lineAssemblyRate || channels != 1 || len(pcm) != 2400 {
		t.Errorf("finished plan rendered %d Hz, %d channels, %d samples, want 24 kHz mono and 2400 frames", rate, channels, len(pcm))
	}
}

func assemblySamples(frames int, channels ...int16) []int16 {
	samples := make([]int16, 0, frames*len(channels))
	for i := 0; i < frames; i++ {
		samples = append(samples, channels...)
	}
	return samples
}

func writeAssemblyPlan(t *testing.T, path string, plan any) {
	t.Helper()
	body, err := json.MarshalIndent(plan, "", "  ")
	requireOK(t, err)
	requireOK(t, os.WriteFile(path, body, 0o644))
}

func assertAssemblySuccess(t *testing.T, result commandResult) {
	t.Helper()
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("line assembly must succeed, got status %d, %s", result.status, result.body)
	}
}

func assertAssemblyFailure(t *testing.T, result commandResult, code string) {
	t.Helper()
	var diagnostic struct {
		Error struct {
			Hint string `json:"hint"`
		} `json:"error"`
	}
	requireOK(t, json.Unmarshal(result.body, &diagnostic))
	if result.status == 0 || result.Error.Code != code || strings.TrimSpace(diagnostic.Error.Hint) == "" {
		t.Fatalf("expected %s with a nonzero status and corrective hint, got status %d, %s", code, result.status, result.body)
	}
}

func readAssemblyCheck(t *testing.T, result commandResult, draft bool) assemblyCheck {
	t.Helper()
	assertAssemblySuccess(t, result)
	var check assemblyCheck
	requireOK(t, json.Unmarshal(result.body, &check))
	if check.Draft == nil || *check.Draft != draft {
		t.Fatalf("expected draft=%t in line check, got %s", draft, result.body)
	}
	return check
}

func readPreparedAssembly(t *testing.T, result commandResult, wantText []string) assemblyPlan {
	t.Helper()
	assertAssemblySuccess(t, result)
	var plan assemblyPlan
	requireOK(t, json.Unmarshal(result.body, &plan))
	if !plan.Draft || len(plan.Lines) != len(wantText) {
		t.Fatalf("expected a draft with one line per nonempty paragraph, got %s", result.body)
	}
	takes := make(map[string]bool)
	for i, line := range plan.Lines {
		if !strings.EqualFold(line.Speaker, "narrator") || strings.Join(strings.Fields(line.Text), " ") != wantText[i] {
			t.Errorf("line %d must be narrator text %q, got %+v", i+1, wantText[i], line)
		}
		path := filepath.Clean(line.Take)
		if strings.TrimSpace(line.Take) == "" || !filepath.IsLocal(path) || path == "." || takes[path] {
			t.Fatalf("line %d needs a distinct relative take path, got %q", i+1, line.Take)
		}
		takes[path] = true
	}
	return plan
}
