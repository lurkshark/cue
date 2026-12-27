package evals_test

import (
	"encoding/json"
	"math"
	"strconv"
	"testing"
)

func Test_CUE_249_ChapterTruePeakUsesMasterPrecisionRule(t *testing.T) {
	pcm := loudnessTone(1000, 1000, 0.06)
	for i := range pcm[:2*100*programFramesPerMS] {
		pcm[i] *= 4
	}
	short := loudnessTone(200, 1000, 0.02)
	// The low target in the last case quantizes this one-count signal to silence.
	quiet := loudnessTone(200, 1000, 0.00003)

	for _, tc := range []struct {
		name           string
		chapters       [][]int16
		target         int
		ceiling        float64
		needsPrecision bool
	}{
		{"chapter spans master", [][]int16{pcm}, -11, -1.04, true},
		{"chapter spans part of master", [][]int16{pcm, short}, -11, -1.04, true},
		{"tenths stay within ceiling and silence has no peak", [][]int16{pcm, quiet}, -35, -1.04, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLoudnessProgram(t, tc.chapters...)
			args := []string{"--loudness", strconv.Itoa(tc.target), "--true-peak", strconv.FormatFloat(tc.ceiling, 'f', 2, 64)}
			checked := f.call(t, append([]string{"check", "program"}, args...)...)
			assertLedgerSuccess(t, checked, f.current)
			var check loudnessManifest
			requireOK(t, json.Unmarshal(checked.body, &check))
			render := readLoudnessRender(t, f, f.call(t, append([]string{"render", "program"}, args...)...))
			assertTargetLoudness(t, render.Manifest, float64(tc.target), tc.ceiling)
			if check.Digest != render.Digest || len(check.Chapters) != len(tc.chapters) {
				t.Fatal("check and render must describe the same mastered audio")
			}

			rate, channels, masterPCM := readListenWAV(t, f.exportArtifact(t, render.programArtifact))
			if rate != 48000 || channels != 2 {
				t.Fatalf("master format = %d Hz, %d channels, want 48000 Hz stereo", rate, channels)
			}
			for i, chapter := range render.Manifest.Chapters {
				if chapter.StartFrame != check.Chapters[i].StartFrame || chapter.EndFrame != check.Chapters[i].EndFrame ||
					chapter.StartFrame < 0 || chapter.EndFrame <= chapter.StartFrame || chapter.EndFrame > len(masterPCM)/2 {
					t.Fatalf("invalid or inconsistent chapter bounds for %s", chapter.Scene)
				}
				slice := masterPCM[2*chapter.StartFrame : 2*chapter.EndFrame]
				if i > 0 {
					if !tc.needsPrecision && measureProgramPCM(slice).TruePeakDBTP != nil {
						t.Fatal("expected the quiet chapter's mastered PCM to have no true peak measurement")
					}
					assertLoudnessReport(t, "check "+chapter.Scene, check.Chapters[i].Loudness, slice)
					assertLoudnessReport(t, "render "+chapter.Scene, chapter.Loudness, slice)
					continue
				}
				measured := measureProgramPCM(slice).TruePeakDBTP
				if measured == nil {
					t.Fatal("chapter PCM is missing a true peak measurement")
				}
				if *measured > tc.ceiling {
					t.Fatalf("chapter PCM true peak = %.9f dBTP, want at or below %g", *measured, tc.ceiling)
				}
				tenths := math.Round(*measured*10) / 10
				if (tenths > tc.ceiling) != tc.needsPrecision {
					t.Fatalf("chapter true peak %.9f rounds to %g with ceiling %g, want precision exception = %t",
						*measured, tenths, tc.ceiling, tc.needsPrecision)
				}

				checkPeak := check.Chapters[i].Loudness["true_peak_dbtp"]
				renderPeak := chapter.Loudness["true_peak_dbtp"]
				if checkPeak != nil && renderPeak != nil && *checkPeak != *renderPeak {
					t.Errorf("check chapter true peak = %g dBTP, render chapter true peak = %g dBTP", *checkPeak, *renderPeak)
				}
				for _, receipt := range []struct {
					name     string
					manifest loudnessManifest
				}{
					{"check", check},
					{"render", render.Manifest},
				} {
					value := receipt.manifest.Chapters[i].Loudness["true_peak_dbtp"]
					if value == nil {
						t.Errorf("%s chapter true peak is absent", receipt.name)
						continue
					}
					if tc.needsPrecision {
						if *value > tc.ceiling || math.Abs(*value-*measured) > 0.005 {
							t.Errorf("%s chapter true peak = %g dBTP, measured %.9f dBTP with ceiling %g", receipt.name, *value, *measured, tc.ceiling)
						}
					} else if *value != tenths {
						t.Errorf("%s chapter true peak = %g dBTP, want %g by ordinary rounding", receipt.name, *value, tenths)
					}
					if len(tc.chapters) == 1 {
						if chapter.StartFrame != 0 || chapter.EndFrame != len(masterPCM)/2 {
							t.Fatal("the only chapter must span the entire master")
						}
						master := receipt.manifest.Loudness["true_peak_dbtp"]
						if master == nil {
							t.Errorf("%s master true peak is absent", receipt.name)
						} else if *value != *master {
							t.Errorf("%s chapter true peak = %g dBTP, master true peak = %g dBTP", receipt.name, *value, *master)
						}
					}
				}
			}
		})
	}
}
