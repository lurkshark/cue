package evals_test

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
)

func Test_CUE_251_HostedLoudnessMasterMatchesCLIWithRecurringPeaks(t *testing.T) {
	const durationMS = 45000
	const frames = durationMS * programFramesPerMS
	const samplesPerMS = 2 * programFramesPerMS
	const target, ceiling = -9, -1
	pcm := loudnessTone(durationMS, 1000, 0.06)
	for second := 0; second < len(pcm); second += 1000 * samplesPerMS {
		for i := second; i < second+100*samplesPerMS; i++ {
			pcm[i] *= 4
		}
	}
	f := newLoudnessProgram(t, pcm)

	result := f.call(t, "render", "program", "--loudness", "-9")
	rendered := readLoudnessRender(t, f, result)
	settings := readLoudnessTargetSettings(t, result, "manifest", target, ceiling)
	if *settings.MaxReduction <= 0 {
		t.Fatal("the recurring peaks must require reduction")
	}
	assertTargetLoudness(t, rendered.Manifest, target, ceiling)
	if reported := editorialField[programManifest](t, result.body, "manifest"); reported.Frames != frames {
		t.Fatalf("CLI reported %d frames, want %d", reported.Frames, frames)
	}

	wav := f.exportArtifact(t, rendered.programArtifact)
	rate, channels, masteredPCM := readListenWAV(t, wav)
	if rate != 48000 || channels != 2 || len(masteredPCM) != 2*frames {
		t.Fatalf("export has %d Hz, %d channels and %d samples, want 48000 Hz, stereo and %d samples", rate, channels, len(masteredPCM), 2*frames)
	}
	if digest := voiceSampleDigest(wav); digest != rendered.Digest {
		t.Fatalf("export digest = %s, want the CLI render digest %s", digest, rendered.Digest)
	}
	measured := measureProgramPCM(masteredPCM)
	if measured.IntegratedLUFS == nil || measured.TruePeakDBTP == nil {
		t.Fatal("export must have measurable integrated loudness and true peak")
	}
	if !(math.Abs(*measured.IntegratedLUFS-target) <= 0.5) {
		t.Errorf("export measured %.6f LUFS, want within 0.5 LU of %d LUFS", *measured.IntegratedLUFS, target)
	}
	if !(*measured.TruePeakDBTP <= ceiling) {
		t.Errorf("export measured %.6f dBTP, want at or below %d dBTP", *measured.TruePeakDBTP, ceiling)
	}

	const start, end = 43980 * programFramesPerMS, 44120 * programFramesPerMS
	const label = "Final recurring peak"
	// Use the default hosted limits for the master and its audition.
	preview := f.run(t, f.now, fmt.Sprintf(`
master = project.program.master({"loudness_lufs": %d})
report(master)
listen(master.clip_frames(%d, %d), label=%q)
`, target, start, end, label))
	receipt := f.readRun(t, preview, label)
	report := workingPreviewReports(t, preview, 1)[0]
	var hosted programManifest
	requireOK(t, json.Unmarshal(report, &hosted))
	if hosted.Digest != rendered.Digest || hosted.Frames != frames || hosted.SampleRate != 48000 || hosted.Channels != 2 {
		t.Fatalf("hosted master differs from the 48 kHz stereo CLI master %s with %d frames: %s", rendered.Digest, frames, report)
	}
	assertListenStereo(t, f.export(t, receipt.Audio[0].Handle), masteredPCM[2*start:2*end])
}
