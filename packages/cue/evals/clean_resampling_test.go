package evals_test

import (
	"encoding/base64"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
)

const resamplingToneAmplitude = 16384 // Half of PCM16 full scale.

func Test_CUE_234_PlaybackPreservesPassbandAndRejectsFalseTones(t *testing.T) {
	for _, tc := range []struct {
		name             string
		sourceRate, rate int
		frequency        int
		mode             string
		channels         int
	}{
		{"stereo_8kHz", 24000, 48000, 8000, "--stereo", 2},
		{"stereo_passband_edge", 24000, 48000, 10800, "--stereo", 2},
		{"compact_passband_edge", 48000, 16000, 7200, "--compact", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sourceFrames := tc.sourceRate/5 + 1
			wav := pcm16WAV(uint32(tc.sourceRate), 1, resamplingTones(tc.sourceRate, sourceFrames, tc.frequency))
			path := filepath.Join(t.TempDir(), "tone.wav")
			requireOK(t, os.WriteFile(path, wav, 0o644))
			result := runCommand(t, "listen", path, tc.mode)
			view := assertListenInterval(t, result, voiceSampleDigest(wav), tc.sourceRate, 0, sourceFrames)
			frames := (sourceFrames*tc.rate + tc.sourceRate - 1) / tc.sourceRate
			pcm := readResamplingPCM(t, listenAudioURL(t, view.AudioURL), tc.rate, tc.channels, frames)
			for channel := range tc.channels {
				assertResamplingSpectrum(t, pcm, tc.channels, channel, tc.rate, tc.rate/10, tc.frequency)
			}
		})
	}
}

func Test_CUE_234_WorkingClipMatchesCleanMasterFrames(t *testing.T) {
	const sourceRate, outputRate = 44100, 48000
	const leftHz, rightHz = 19800, 6200
	const sourceFrames = sourceRate/5 + 1
	const outputFrames = (sourceFrames*outputRate + sourceRate - 1) / sourceRate
	f := newImmutableClipFixture(t, sourceRate, 2, resamplingTones(sourceRate, sourceFrames, leftHz, rightHz))
	master := readMixArtifact(t, f, callMix(t, f, "master", "01"), "master")
	_, pcm := exportMix(t, f, master)
	if got := len(pcm) / 2; got != outputFrames {
		t.Fatalf("master has %d frames, want %d", got, outputFrames)
	}
	assertResamplingSpectrum(t, pcm, 2, 0, outputRate, outputRate/10, leftHz)
	assertResamplingSpectrum(t, pcm, 2, 1, outputRate, outputRate/10, rightHz)

	const start, end = 4327, 6129
	result := f.run(t, f.now, fmt.Sprintf(`listen(%s.clip_frames(%d, %d), label="interior")`, clipTakeAudio, start, end))
	clip := f.readRun(t, result, "interior").Audio[0]
	assertListenStereo(t, f.export(t, clip.Handle), pcm[2*start:2*end])
}

func Test_CUE_234_VoiceReferenceMatchesCleanStereoPlayback(t *testing.T) {
	const sourceRate, outputRate, frequency = 24000, 48000, 8000
	f := newSeedScene(t)
	path := f.inputs["pilot"]
	requireOK(t, os.WriteFile(path, pcm16WAV(sourceRate, 1, resamplingTones(sourceRate, sourceRate, frequency)), 0o644))
	pilot := f.permit(t, "pilot")
	f.permit(t, "dispatcher")
	f.writeScene(t)

	output := filepath.Join(t.TempDir(), "compiled.json")
	assertProjectResult(t, runStrategyCommand(t, "", "compile", "01", "--out", output), f.current)
	body, err := os.ReadFile(output)
	requireOK(t, err)
	job := decodeSeedJob(t, body)
	if len(job.References) != 2 {
		t.Fatalf("compiled request has %d references, want 2", len(job.References))
	}
	assertSeedReferenceIdentity(t, 0, job.References[0], pilot)
	wav, err := base64.StdEncoding.DecodeString(job.References[0].Data)
	requireOK(t, err)
	pcm := readResamplingPCM(t, wav, outputRate, 2, outputRate)
	assertResamplingSpectrum(t, pcm, 2, 0, outputRate, outputRate/10, frequency)

	view := readListenResult(t, runCommand(t, "listen", path, "--stereo"))
	assertListenStereo(t, listenAudioURL(t, view.AudioURL), pcm)
}

func Test_CUE_234_LineRenderPreservesPassbandAndRejectsAliases(t *testing.T) {
	const sourceRate, outputRate = 48000, 24000
	const passbandHz, stopbandHz = 10800, 14000
	const sourceFrames = sourceRate / 5
	dir := t.TempDir()
	lines := make([]assemblyLine, 0, 2)
	for _, hz := range []int{passbandHz, stopbandHz} {
		name := fmt.Sprintf("%d Hz.wav", hz)
		wav := pcm16WAV(sourceRate, 1, resamplingTones(sourceRate, sourceFrames, hz))
		requireOK(t, os.WriteFile(filepath.Join(dir, name), wav, 0o644))
		lines = append(lines, assemblyLine{Speaker: "Narrator", Text: "Synthetic tone.", Take: name})
	}
	plan, out := filepath.Join(dir, "lines.json"), filepath.Join(dir, "render.wav")
	writeAssemblyPlan(t, plan, assemblyPlan{Lines: lines})
	assertAssemblySuccess(t, runCommand(t, "render", "--lines", plan, "--out", out))
	wav, err := os.ReadFile(out)
	requireOK(t, err)
	const lineFrames = outputRate / 5
	pcm := readResamplingPCM(t, wav, outputRate, 1, 2*lineFrames)
	assertResamplingSpectrum(t, pcm, 1, 0, outputRate, outputRate/10, passbandHz)
	assertResamplingRejection(t, pcm[lineFrames+outputRate/20:lineFrames+3*outputRate/20], stopbandHz)
}

func Test_CUE_234_SoundSearchFindsAnInBandMatchAcrossRates(t *testing.T) {
	const sourceRate, targetRate = 48000, 16000
	const sampleMS, atMS, durationMS = 80, 137, 400
	const sampleSeconds = float64(sampleMS) / 1000
	sweep := func(seconds float64) float64 {
		return 1000 * math.Sin(2*math.Pi*(700+1250*seconds/sampleSeconds)*seconds)
	}
	// The 13 kHz tone dominates the source but exceeds the target's Nyquist
	// frequency. Both rates contain the same quiet in-band sweep.
	envelope := func(seconds float64) float64 {
		value := math.Sin(math.Pi * seconds / sampleSeconds)
		return value * value
	}
	sample := make([]int16, sampleMS*sourceRate/1000)
	for i := range sample {
		seconds := float64(i) / sourceRate
		highTone := 28000 * math.Sin(2*math.Pi*13000*seconds)
		sample[i] = int16(math.Round(envelope(seconds) * (sweep(seconds) + highTone)))
	}
	target := make([]int16, durationMS*targetRate/1000)
	for i := range sampleMS * targetRate / 1000 {
		seconds := float64(i) / targetRate
		target[atMS*targetRate/1000+i] = int16(math.Round(envelope(seconds) * sweep(seconds)))
	}
	dir := t.TempDir()
	samplePath, targetPath := filepath.Join(dir, "sample.wav"), filepath.Join(dir, "target.wav")
	requireOK(t, os.WriteFile(samplePath, pcm16WAV(sourceRate, 1, sample), 0o644))
	wav := pcm16WAV(targetRate, 1, target)
	requireOK(t, os.WriteFile(targetPath, wav, 0o644))
	result := runCommand(t, "windows", targetPath, "--sound", samplePath)
	candidates := readListeningCandidates(t, result, voiceSampleDigest(wav), durationMS)
	match := candidateNear(t, candidates, atMS, 1, func(c listeningCandidate) int { return c.StartMS })
	if match.Uncertain == nil || *match.Uncertain {
		t.Errorf("the matching in-band sweep at %d ms should be a confident candidate, got %+v", atMS, match)
	}
}

func Test_CUE_235_CompactPlaybackRejectsOutOfBandTones(t *testing.T) {
	for _, tc := range []struct{ rate, hz int }{{48000, 9000}, {48000, 10000}, {48000, 17300}, {44100, 15300}} {
		t.Run(fmt.Sprintf("%dHz_at_%dHz", tc.hz, tc.rate), func(t *testing.T) {
			const compactRate = 16000
			frames := tc.rate / 5
			wav := pcm16WAV(uint32(tc.rate), 1, resamplingTones(tc.rate, frames, tc.hz))
			path := filepath.Join(t.TempDir(), "out of band.wav")
			requireOK(t, os.WriteFile(path, wav, 0o644))
			view := assertListenInterval(t, runCommand(t, "listen", path), voiceSampleDigest(wav), tc.rate, 0, frames)
			pcm := readResamplingPCM(t, listenAudioURL(t, view.AudioURL), compactRate, 1, compactRate/5)
			assertResamplingRejection(t, pcm[compactRate/20:3*compactRate/20], tc.hz)
		})
	}
}

func Test_CUE_236_ResampledPlaybackSaturatesAtBothPCMLimits(t *testing.T) {
	const sourceRate = 24000
	const sourceFrames = sourceRate / 10
	// These four values sample a 6 kHz sinusoid whose peak is 26000*sqrt(2).
	// Both signed peaks occur halfway between source frames.
	cycle := []int16{26000, 26000, -26000, -26000}
	pcm := make([]int16, sourceFrames)
	for i := range pcm {
		pcm[i] = cycle[i%len(cycle)]
	}
	path := filepath.Join(t.TempDir(), "intersample peaks.wav")
	requireOK(t, os.WriteFile(path, pcm16WAV(sourceRate, 1, pcm), 0o644))
	for _, tc := range []struct {
		mode                               string
		rate, channels, positive, negative int
	}{
		{"--stereo", 48000, 2, 2401, 2405},
		{"--compact", 16000, 1, 803, 807},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			view := readListenResult(t, runCommand(t, "listen", path, tc.mode))
			output := readResamplingPCM(t, listenAudioURL(t, view.AudioURL), tc.rate, tc.channels, tc.rate/10)
			for channel := range tc.channels {
				if got := output[tc.positive*tc.channels+channel]; got != 32767 {
					t.Errorf("channel %d positive peak at frame %d = %d, want 32767", channel+1, tc.positive, got)
				}
				if got := output[tc.negative*tc.channels+channel]; got != -32768 {
					t.Errorf("channel %d negative peak at frame %d = %d, want -32768", channel+1, tc.negative, got)
				}
			}
		})
	}
}

func resamplingTones(rate, frames int, frequencies ...int) []int16 {
	pcm := make([]int16, frames*len(frequencies))
	for frame := range frames {
		for channel, hz := range frequencies {
			phase := 2*math.Pi*float64(frame*hz%rate)/float64(rate) + 0.37
			pcm[frame*len(frequencies)+channel] = int16(math.Round(resamplingToneAmplitude * math.Sin(phase)))
		}
	}
	return pcm
}

func readResamplingPCM(t *testing.T, wav []byte, rate, channels, frames int) []int16 {
	t.Helper()
	gotRate, gotChannels, pcm := readListenWAV(t, wav)
	if gotRate != rate || gotChannels != channels || len(pcm) != frames*channels {
		t.Fatalf("WAV has %d Hz, %d channels, %d samples, want %d Hz, %d channels, %d samples",
			gotRate, gotChannels, len(pcm), rate, channels, frames*channels)
	}
	return pcm
}

func assertResamplingSpectrum(t *testing.T, pcm []int16, channels, channel, rate, start, fundamentalHz int) {
	t.Helper()
	// All tones and rate ratios in these fixtures repeat in 10 ms, so their
	// steady-state spectrum falls on 100 Hz bins without window leakage.
	frames := rate / 100
	var strongest, level float64
	var strongestHz int
	for bin := 0; bin <= frames/2; bin++ {
		var sine, cosine float64
		for i := range frames {
			angle := 2 * math.Pi * float64(bin*i) / float64(frames)
			sample := float64(pcm[(start+i)*channels+channel])
			sin, cos := math.Sincos(angle)
			sine += sample * sin
			cosine += sample * cos
		}
		amplitude := 2 * math.Hypot(sine, cosine) / float64(frames)
		if bin == 0 || bin == frames/2 {
			amplitude /= 2
		}
		if hz := bin * 100; hz == fundamentalHz {
			level = amplitude
		} else if amplitude > strongest {
			strongest, strongestHz = amplitude, hz
		}
	}
	if db := 20 * math.Log10(level/resamplingToneAmplitude); math.Abs(db) > 0.5 {
		t.Errorf("channel %d %d Hz tone changed by %.2f dB, want within 0.5 dB", channel+1, fundamentalHz, db)
	}
	if db := 20 * math.Log10(strongest/resamplingToneAmplitude); db > -70 {
		t.Errorf("channel %d false tone at %d Hz is %.2f dB relative to the input, want at most -70 dB", channel+1, strongestHz, db)
	}
}

func assertResamplingRejection(t *testing.T, pcm []int16, frequency int) {
	t.Helper()
	var squares float64
	for _, sample := range pcm {
		squares += float64(sample) * float64(sample)
	}
	rms := math.Sqrt(squares / float64(len(pcm)))
	if db := 20 * math.Log10(rms/(resamplingToneAmplitude/math.Sqrt2)); db > -70 {
		t.Errorf("%d Hz input left %.2f dB of output relative to the tone, want at most -70 dB", frequency, db)
	}
}
