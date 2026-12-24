package evals_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func Test_CUE_109_BypassAndBandFiltersOnBothChannels(t *testing.T) {
	const frames = reelRate / 2
	input := treatmentTones(frames, 120, 1800, 12000)
	f := newTreatmentFile(t, input)

	t.Run("empty settings", func(t *testing.T) {
		assertListenStereo(t, f.render(t, `{}`), input)
	})
	t.Run("explicit dry settings", func(t *testing.T) {
		assertListenStereo(t, f.render(t, `{"gain_db":0,"pan":0,"acoustics":{"width":1}}`), input)
	})
	t.Run("band pass", func(t *testing.T) {
		filtered := treatmentPCM(t, f.render(t, `{"acoustics":{"highpass_hz":600,"lowpass_hz":5000}}`), frames)
		// Measure the three tones separately after the initial transient.
		for channel := range 2 {
			assertTreatmentToneRatio(t, input, filtered, channel, 120, 100, 400, 0, 0.30)
			assertTreatmentToneRatio(t, input, filtered, channel, 1800, 100, 400, 0.70, 1.15)
			assertTreatmentToneRatio(t, input, filtered, channel, 12000, 100, 400, 0, 0.50)
		}
	})
}

func Test_CUE_109_FadesAndGainFeedTheFilters(t *testing.T) {
	const frames = 80 * reelFramesPerMS
	input := slices.Repeat([]int16{12000, -8000}, frames)
	f := newTreatmentFile(t, input)
	const envelope = `"fade_in_ms":30,"fade_out_ms":30,"gain_db":-6.020599913279624`
	enveloped := treatmentPCM(t, f.render(t, `{`+envelope+`}`), frames)
	assertTreatmentFrame(t, enveloped, 40*reelFramesPerMS, 6000, -4000, 1)
	for _, frame := range []int{0, frames - 1} {
		assertTreatmentFrame(t, enveloped, frame, 0, 0, 10)
	}
	for _, ms := range []int{15, 65} {
		assertTreatmentFrame(t, enveloped, ms*reelFramesPerMS, 3000, -2000, 10)
	}

	const filter = `"acoustics":{"lowpass_hz":100}`
	preprocessed := newTreatmentFile(t, enveloped)
	want := treatmentPCM(t, preprocessed.render(t, `{`+filter+`}`), frames)
	got := treatmentPCM(t, f.render(t, `{`+filter+`,`+envelope+`}`), frames)
	for i, sample := range got {
		// Allow for PCM16 rounding in the intermediate WAV of the reference path.
		if math.Abs(float64(sample)-float64(want[i])) > 3 {
			t.Fatalf("filtering the envelope at frame %d channel %d yielded %d, want %d within 3 PCM counts", i/2, i%2, sample, want[i])
		}
	}
}

func Test_CUE_109_RejectsInvalidFrequenciesAndNonfiniteGain(t *testing.T) {
	input := listenStereoSamples(481)
	f := newTreatmentFile(t, input)
	for _, tc := range []struct{ name, settings string }{
		{"inverted band", `{"acoustics":{"highpass_hz":4000,"lowpass_hz":3000}}`},
		{"equal cutoffs", `{"acoustics":{"highpass_hz":1000,"lowpass_hz":1000}}`},
		{"zero high-pass", `{"acoustics":{"highpass_hz":0}}`},
		{"Nyquist cutoff", `{"acoustics":{"lowpass_hz":24000}}`},
		{"above Nyquist", `{"acoustics":{"highpass_hz":25000}}`},
		{"unrepresentable cutoff", `{"acoustics":{"lowpass_hz":1e309}}`},
		{"unrepresentable gain", `{"gain_db":-1e309}`},
	} {
		t.Run(tc.name, func(t *testing.T) { f.reject(t, tc.settings) })
	}
	clip := newImmutableClipFixture(t, reelRate, 2, input)
	t.Run("hosted NaN cutoff", func(t *testing.T) {
		clip.rejectOperation(t, `audio.treat(a, acoustics={"highpass_hz": float("nan")})`)
	})
	t.Run("hosted infinite gain", func(t *testing.T) {
		clip.rejectOperation(t, `audio.treat(a, gain_db=float("+inf"))`)
	})
}

func Test_CUE_110_WidthPreservesMidpointAndPanAttenuatesTheOppositeChannel(t *testing.T) {
	const frames = 481
	f := newTreatmentFile(t, slices.Repeat([]int16{10000, -3000}, frames))
	for _, tc := range []struct {
		name, settings string
		left, right    int
	}{
		{"mono width", `{"acoustics":{"width":0}}`, 3500, 3500},
		{"double width", `{"acoustics":{"width":2}}`, 16500, -9500},
		{"hard left", `{"pan":-1}`, 10000, 0},
		{"hard right", `{"pan":1}`, 0, -3000},
		{"half right", `{"pan":0.5}`, 5000, -3000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := treatmentPCM(t, f.render(t, tc.settings), frames)
			for frame := range frames {
				assertTreatmentFrame(t, got, frame, tc.left, tc.right, 1)
			}
		})
	}
}

func Test_CUE_110_PanSweepsLinearlyAndLeavesHostedInputIntact(t *testing.T) {
	const frames = 481
	input := slices.Repeat([]int16{12000, -8000}, frames)
	f := newImmutableClipFixture(t, reelRate, 2, input)
	result := f.run(t, f.now, `source = `+clipTakeAudio+`
settings = {"pan": -1, "acoustics": {"end_pan": 1}}
listen(audio.treat(source, **settings), label="Sweep")
listen(source, label="Dry input")
`)
	run := f.readRun(t, result, "Sweep", "Dry input")
	got := f.samples(t, run.Audio[0].Handle, frames)
	for frame := range frames {
		pan := -1 + 2*float64(frame)/float64(frames-1)
		left := int(math.Round(12000 * (1 - max(0, pan))))
		right := int(math.Round(-8000 * (1 + min(0, pan))))
		assertTreatmentFrame(t, got, frame, left, right, 1)
	}
	assertListenStereo(t, f.export(t, run.Audio[1].Handle), input)
}

func Test_CUE_110_RejectsInvalidWidthAndPanBeforeOutput(t *testing.T) {
	input := listenStereoSamples(481)
	f := newTreatmentFile(t, input)
	for _, tc := range []struct{ name, settings string }{
		{"negative width", `{"acoustics":{"width":-0.01}}`},
		{"excessive width", `{"acoustics":{"width":2.01}}`},
		{"pan below left", `{"pan":-1.01}`},
		{"pan past right", `{"pan":1.01}`},
		{"end pan past right", `{"pan":0,"acoustics":{"end_pan":1.01}}`},
	} {
		t.Run(tc.name, func(t *testing.T) { f.reject(t, tc.settings) })
	}
	clip := newImmutableClipFixture(t, reelRate, 2, input)
	clip.rejectOperation(t, `audio.treat(a, acoustics={"end_pan": float("nan")})`)
}

func Test_CUE_111_ImpulseReturnsHaveExactFramesAndHostedParity(t *testing.T) {
	const frames = 73
	const impulse = frames - 1
	input := make([]int16, 2*frames)
	input[2*impulse], input[2*impulse+1] = 16000, 8000
	f := newTreatmentFile(t, input)
	want := make([]int16, 2*(frames+500*reelFramesPerMS))
	want[2*impulse+1] = 8000 // Hard right on the direct signal only.
	var reflections []string
	for i := range 12 {
		delay := i + 1
		if i == 11 {
			delay = 500
		}
		channel := i % 2
		gain := -6.020599913279624 * float64(channel+1)
		reflections = append(reflections, fmt.Sprintf(`{"delay_ms":%d,"gain_db":%.15f,"pan":%d}`, delay, gain, 2*channel-1))
		// The wet signal starts from (16000+8000)/2. Each tap has its own gain and pan.
		want[2*(impulse+delay*reelFramesPerMS)+channel] = int16(6000 / (channel + 1))
	}
	settings := `{"pan":1,"acoustics":{"reflections":[` + strings.Join(reflections, ",") + `]}}`
	wav := f.render(t, settings)
	got := treatmentPCM(t, wav, len(want)/2)
	for i, sample := range got {
		tolerance := 0
		if want[i] != 0 {
			tolerance = 1
		}
		if math.Abs(float64(sample)-float64(want[i])) > float64(tolerance) {
			t.Fatalf("impulse treatment frame %d channel %d = %d, want %d within %d PCM counts", i/2, i%2, sample, want[i], tolerance)
		}
	}

	clip := newImmutableClipFixture(t, reelRate, 2, input)
	result := clip.run(t, clip.now, `source = `+clipTakeAudio+`
settings = `+settings+`
listen(audio.treat(source, **settings), label="Room returns")
listen(source, label="Dry impulse")
`)
	run := clip.readRun(t, result, "Room returns", "Dry impulse")
	assertListenStereo(t, clip.export(t, run.Audio[0].Handle), got)
	assertListenStereo(t, clip.export(t, run.Audio[1].Handle), input)
}

func Test_CUE_111_ReflectionsUseFilteredMonoAndTheirOwnLowPass(t *testing.T) {
	const frames = 250 * reelFramesPerMS
	const delay = 300
	const returnedFrames = frames + delay*reelFramesPerMS
	input := treatmentTones(frames, 120, 1800, 12000)
	f := newTreatmentFile(t, input)
	const tap = `"reflections":[{"delay_ms":300,"gain_db":-6,"pan":-1`
	reference := treatmentPCM(t, f.render(t, `{"pan":1,"acoustics":{`+tap+`}]}}`), returnedFrames)
	preFiltered := readTreatmentPCM(t, f.render(t, `{"pan":1,"acoustics":{"highpass_hz":600,`+tap+`}]}}`))
	tapFiltered := readTreatmentPCM(t, f.render(t, `{"pan":1,"acoustics":{"highpass_hz":600,`+tap+`,"lowpass_hz":2600}]}}`))
	if len(preFiltered) < 2*returnedFrames || len(tapFiltered) < 2*returnedFrames {
		t.Fatalf("return tail was shortened: got %d and %d frames, need at least %d", len(preFiltered)/2, len(tapFiltered)/2, returnedFrames)
	}
	const start, end = delay + 100, delay + 200
	assertTreatmentToneRatio(t, reference, preFiltered, 0, 120, start, end, 0, 0.30)
	assertTreatmentToneRatio(t, preFiltered, tapFiltered, 0, 12000, start, end, 0, 0.35)
	assertTreatmentToneRatio(t, reference, tapFiltered, 0, 1800, start, end, 0.65, 1.15)
	// Changing the tap's low-pass leaves the direct audio on the right unchanged.
	for frame := range frames {
		if got, want := tapFiltered[2*frame+1], preFiltered[2*frame+1]; got != want {
			t.Fatalf("return low-pass changed direct frame %d from %d to %d", frame, want, got)
		}
	}
}

func Test_CUE_111_RejectsInvalidReturnsBeforeOutput(t *testing.T) {
	f := newTreatmentFile(t, listenStereoSamples(481))
	const valid = `{"delay_ms":1,"gain_db":-6}`
	for _, tc := range []struct{ name, taps string }{
		{"too many returns", strings.Join(slices.Repeat([]string{valid}, 13), ",")},
		{"zero delay", valid + `,{"delay_ms":0,"gain_db":-6}`},
		{"excessive delay", `{"delay_ms":501,"gain_db":-6}`},
		{"unity gain", `{"delay_ms":20,"gain_db":0}`},
		{"positive gain", `{"delay_ms":20,"gain_db":3}`},
		{"invalid return pan", `{"delay_ms":20,"gain_db":-6,"pan":-1.01}`},
		{"invalid return cutoff", `{"delay_ms":20,"gain_db":-6,"lowpass_hz":24000}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.reject(t, `{"acoustics":{"reflections":[`+tc.taps+`]}}`)
		})
	}
}

type treatmentFileFixture struct {
	playbackFixture
	dir string
}

const treatmentSource = "dry chime.wav"

func newTreatmentFile(t *testing.T, pcm []int16) treatmentFileFixture {
	t.Helper()
	f := treatmentFileFixture{newClipPlayback(t), t.TempDir()}
	path := filepath.Join(f.dir, treatmentSource)
	original := pcm16WAV(reelRate, 2, pcm)
	requireOK(t, os.WriteFile(path, original, 0o600))
	t.Cleanup(func() {
		if got := readPlaybackWAV(t, f.dir, treatmentSource); !slices.Equal(got, original) {
			t.Error("treatment changed the source WAV")
		}
	})
	return f
}

func (f treatmentFileFixture) runTreatment(t *testing.T, settings string) (commandResult, string) {
	t.Helper()
	dir := t.TempDir()
	settingsPath, out := filepath.Join(dir, "room settings.json"), filepath.Join(dir, "treated chime.wav")
	requireOK(t, os.WriteFile(settingsPath, []byte(settings), 0o600))
	return f.reopen(t, f.dir, f.now, "treat", treatmentSource, settingsPath, "--out", out), out
}

func (f treatmentFileFixture) render(t *testing.T, settings string) []byte {
	t.Helper()
	result, out := f.runTreatment(t, settings)
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("treat with %s failed: %s", settings, result.body)
	}
	wav, err := os.ReadFile(out)
	requireOK(t, err)
	return wav
}

func (f treatmentFileFixture) reject(t *testing.T, settings string) {
	t.Helper()
	result, out := f.runTreatment(t, settings)
	assertInterviewRejection(t, result)
	if result.Error.Code == "USAGE" {
		t.Errorf("invalid settings need a treatment diagnostic, got %s", result.body)
	}
	assertPlaybackFileAbsent(t, out)
}

func treatmentPCM(t *testing.T, wav []byte, frames int) []int16 {
	t.Helper()
	pcm := readTreatmentPCM(t, wav)
	if len(pcm) != 2*frames {
		t.Fatalf("treatment returned %d frames, want %d", len(pcm)/2, frames)
	}
	return pcm
}

func readTreatmentPCM(t *testing.T, wav []byte) []int16 {
	t.Helper()
	rate, channels, pcm := readListenWAV(t, wav)
	if rate != reelRate || channels != 2 {
		t.Fatalf("treatment returned %d Hz and %d channels, want stereo at %d Hz", rate, channels, reelRate)
	}
	return pcm
}

func assertTreatmentFrame(t *testing.T, pcm []int16, frame, left, right, tolerance int) {
	t.Helper()
	gotLeft, gotRight := pcm[2*frame], pcm[2*frame+1]
	if math.Abs(float64(int(gotLeft)-left)) > float64(tolerance) || math.Abs(float64(int(gotRight)-right)) > float64(tolerance) {
		t.Fatalf("frame %d = (%d, %d), want (%d, %d) within %d PCM counts", frame, gotLeft, gotRight, left, right, tolerance)
	}
}

func treatmentTones(frames int, frequencies ...int) []int16 {
	pcm := make([]int16, 2*frames)
	for frame := range frames {
		var left, right float64
		for _, hz := range frequencies {
			phase := 2 * math.Pi * float64(hz*frame) / reelRate
			left += 2500 * math.Sin(phase)
			right += 1500 * math.Cos(phase)
		}
		pcm[2*frame], pcm[2*frame+1] = int16(math.Round(left)), int16(math.Round(right))
	}
	return pcm
}

func assertTreatmentToneRatio(t *testing.T, dry, wet []int16, channel, hz, startMS, endMS int, minRatio, maxRatio float64) {
	t.Helper()
	start, end := startMS*reelFramesPerMS, endMS*reelFramesPerMS
	amplitude := func(pcm []int16) float64 {
		var real, imag float64
		for frame := start; frame < end; frame++ {
			phase := 2 * math.Pi * float64(hz*frame) / reelRate
			sample := float64(pcm[2*frame+channel])
			real += sample * math.Cos(phase)
			imag += sample * math.Sin(phase)
		}
		return 2 * math.Hypot(real, imag) / float64(end-start)
	}
	baseline := amplitude(dry)
	if baseline < 100 {
		t.Fatalf("expected a measurable %d Hz reference tone on channel %d, got %.1f PCM counts", hz, channel, baseline)
	}
	if ratio := amplitude(wet) / baseline; ratio < minRatio || ratio > maxRatio {
		t.Errorf("%d Hz on channel %d retained %.3f of reference amplitude, want %.2f–%.2f", hz, channel, ratio, minRatio, maxRatio)
	}
}
