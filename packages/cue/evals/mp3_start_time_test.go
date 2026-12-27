package evals_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func Test_CUE_232_MP3UsesOriginalPCMClock(t *testing.T) {
	for _, tc := range []struct {
		file           string
		rate, channels int
		trim           mp3Trim
	}{
		{"mp3-trim-info-48k.mp3", 48000, 2, mp3Trim{2257, 431}},
		{"mp3-trim-xing-24k.mp3", 24000, 1, mp3Trim{1681, 239}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			input, err := os.ReadFile(filepath.Join("testdata", tc.file))
			requireOK(t, err)
			digest := fmt.Sprintf("%x", sha256.Sum256(input))
			path := filepath.Join(t.TempDir(), tc.file)
			requireOK(t, os.WriteFile(path, input, 0o644))
			root, current, source := sceneBookProject(t, "integrated-scene@1")
			current = writeBookScene(t, current, "01", readyScene(source))

			probe := runRecordingCommand(t, "probe", path)
			assertTrimmedAudioFacts(t, probe, tc.rate, tc.channels, tc.rate, digest, &tc.trim)
			filePCM := mp3ListenPCM(t, path, digest, tc.rate, tc.rate)
			assertMP3ToneClock(t, filePCM)

			// A narrow analysis window must find the onset as well as use the
			// original frame numbers. Full analysis must stop at the trimmed EOF.
			assertMP3ToneAnalysis(t, path, tc.rate)
			assertAnalysisInterval(t, readSignalAnalysis(t, runRecordingCommand(t, "analyze", path)), tc.rate, 0, tc.rate)

			// At 48 kHz, compare every sample with the matching interval of the
			// same MP3 decoded without its gapless marker.
			if tc.rate == 48000 {
				unmarked := bytes.Clone(input)
				clear(unmarked[36:40]) // The Info marker in this stereo LAME fixture.
				unmarkedPath := filepath.Join(t.TempDir(), "unmarked.mp3")
				requireOK(t, os.WriteFile(unmarkedPath, unmarked, 0o644))
				unmarkedDigest := fmt.Sprintf("%x", sha256.Sum256(unmarked))
				unmarkedPCM := mp3ListenPCM(t, unmarkedPath, unmarkedDigest, tc.rate, tc.rate+tc.trim.start+tc.trim.end)
				want := unmarkedPCM[2*tc.trim.start : len(unmarkedPCM)-2*tc.trim.end]
				if !slices.Equal(filePCM, want) {
					t.Errorf("whole-file playback does not match the decoded PCM after removing %d leading and %d trailing frames", tc.trim.start, tc.trim.end)
				}
			}

			current, take := importRecording(t, current, path, "01", "performance", "tone")
			requireOK(t, os.Remove(path))
			storedRecording(t, root, input)
			show := runRecordingCommand(t, "show", take.Ref)
			assertProjectResult(t, show, current)
			assertTrimmedAudioFacts(t, show, tc.rate, tc.channels, tc.rate, digest, &tc.trim)
			assertRecordingCheck(t, current, "01", currentRecording("performance", take))
			if takePCM := mp3ListenPCM(t, take.Ref, digest, tc.rate, tc.rate); !slices.Equal(takePCM, filePCM) {
				t.Error("retained take playback differs from standalone playback")
			}
			assertMP3ToneAnalysis(t, take.Ref, tc.rate)

			mix := runRecordingCommand(t, "mix-check", "01")
			assertProjectResult(t, mix, current)
			var report mixReport
			requireOK(t, json.Unmarshal(mix.body, &report))
			if report.SourceFrames != tc.rate || report.SourceDurationMS != 1000 || report.Frames != 48000 {
				t.Errorf("one-second take must mix as %d source frames and 48000 output frames, got %s", tc.rate, mix.body)
			}
		})
	}
}

func Test_CUE_233_UnstatedOrImpossibleMP3TrimUsesWholeDecode(t *testing.T) {
	input, err := os.ReadFile("testdata/mp3-trim-short-48k.mp3")
	requireOK(t, err)
	// The LAME fixture has one Info frame and three audio frames. Its complete
	// decode has 4,608 frames. A 4,095-sample delay or padding, paired with the
	// fixture's other value, would cause the decoder trims to consume the file.
	const rate, frames = 48000, 4 * 1152
	const infoMarker, lameTag = 36, 156
	withoutInfo := bytes.Clone(input)
	clear(withoutInfo[infoMarker : infoMarker+4])
	withoutGapless := bytes.Clone(input)
	clear(withoutGapless[lameTag : lameTag+36])
	badDelay := mp3WithLAMETrim(input, lameTag, 4095, 1440)
	badPadding := mp3WithLAMETrim(input, lameTag, 576, 4095)

	_, current, source := sceneBookProject(t, "integrated-scene@1")
	current = writeBookScene(t, current, "01", readyScene(source))
	inputs := t.TempDir()
	baselinePath := filepath.Join(inputs, "baseline.mp3")
	requireOK(t, os.WriteFile(baselinePath, withoutInfo, 0o644))
	baselineDigest := fmt.Sprintf("%x", sha256.Sum256(withoutInfo))
	baseline := mp3ListenPCM(t, baselinePath, baselineDigest, rate, frames)
	if listenPeak(baseline) == 0 {
		t.Fatal("expected a tone in the full decoded stream")
	}
	for _, tc := range []struct {
		id    string
		input []byte
	}{
		{"no-info", withoutInfo},
		{"no-gapless-values", withoutGapless},
		{"bad-delay", badDelay},
		{"bad-padding", badPadding},
	} {
		t.Run(tc.id, func(t *testing.T) {
			path := filepath.Join(inputs, tc.id+".mp3")
			requireOK(t, os.WriteFile(path, tc.input, 0o644))
			digest := fmt.Sprintf("%x", sha256.Sum256(tc.input))
			assertTrimmedAudioFacts(t, runRecordingCommand(t, "probe", path), rate, 2, frames, digest, nil)
			pcm := mp3ListenPCM(t, path, digest, rate, frames)
			if !slices.Equal(pcm, baseline) {
				t.Error("playback differs from the same stream without the Info header")
			}
			assertAnalysisInterval(t, readSignalAnalysis(t, runRecordingCommand(t, "analyze", path)), rate, 0, frames)

			var take recordingView
			current, take = importRecording(t, current, path, "01", "performance", tc.id)
			show := runRecordingCommand(t, "show", take.Ref)
			assertProjectResult(t, show, current)
			assertTrimmedAudioFacts(t, show, rate, 2, frames, digest, nil)
		})
	}

	wav := pcm16WAV(rate, 1, []int16{1000, -1000, 1000})
	wavPath := filepath.Join(inputs, "tone.wav")
	requireOK(t, os.WriteFile(wavPath, wav, 0o644))
	wavDigest := fmt.Sprintf("%x", sha256.Sum256(wav))
	assertTrimmedAudioFacts(t, runRecordingCommand(t, "probe", wavPath), rate, 1, 3, wavDigest, nil)
	current, take := importRecording(t, current, wavPath, "01", "performance", "wav")
	show := runRecordingCommand(t, "show", take.Ref)
	assertProjectResult(t, show, current)
	assertTrimmedAudioFacts(t, show, rate, 1, 3, wavDigest, nil)
}

type mp3Trim struct{ start, end int }

func assertTrimmedAudioFacts(t *testing.T, result commandResult, rate, channels, frames int, digest string, trim *mp3Trim) {
	t.Helper()
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("audio metadata must be readable, got %s", result.body)
	}
	var got struct {
		SampleRate int             `json:"sample_rate"`
		Channels   int             `json:"channels"`
		Frames     int             `json:"frames"`
		DurationMS int             `json:"duration_ms"`
		Digest     string          `json:"digest"`
		StartTrim  json.RawMessage `json:"start_trim_frames"`
		EndTrim    json.RawMessage `json:"end_trim_frames"`
	}
	requireOK(t, json.Unmarshal(result.body, &got))
	duration := (frames*1000 + rate - 1) / rate
	if got.SampleRate != rate || got.Channels != channels || got.Frames != frames || got.DurationMS != duration || got.Digest != digest {
		t.Errorf("want %d Hz, %d channels, %d frames, %d ms and digest %s, got %s", rate, channels, frames, duration, digest, result.body)
	}
	if trim == nil {
		if string(got.StartTrim) != "null" || string(got.EndTrim) != "null" {
			t.Errorf("want explicit null for both trim fields, got %s", result.body)
		}
	} else if string(got.StartTrim) != fmt.Sprint(trim.start) || string(got.EndTrim) != fmt.Sprint(trim.end) {
		t.Errorf("want %d leading and %d trailing frames trimmed, got %s", trim.start, trim.end, result.body)
	}
}

func mp3ListenPCM(t *testing.T, source, digest string, rate, frames int) []int16 {
	t.Helper()
	view := assertListenInterval(t, runRecordingCommand(t, "listen", source, "--stereo"), digest, rate, 0, frames)
	outputRate, channels, pcm := readListenWAV(t, listenAudioURL(t, view.AudioURL))
	wantFrames := (frames*48000 + rate - 1) / rate
	if outputRate != 48000 || channels != 2 || len(pcm) != 2*wantFrames {
		t.Errorf("want %d frames at 48 kHz stereo, got %d samples at %d Hz with %d channels", wantFrames, len(pcm), outputRate, channels)
	}
	return pcm
}

func assertMP3ToneClock(t *testing.T, pcm []int16) {
	t.Helper()
	const rate, threshold = 48000, 4096
	if len(pcm) < 2*rate {
		t.Fatalf("need at least one second of stereo PCM to check the tone, got %d samples", len(pcm))
	}
	const firstMS = 2 * (rate / 1000)
	if listenPeak(pcm[:firstMS]) < threshold || listenPeak(pcm[2*rate-firstMS:2*rate]) < threshold {
		t.Error("the tones at the original start and end must survive trimming")
	}
	onset := -1
	for frame := 480 * (rate / 1000); frame < 600*(rate/1000); frame++ {
		if listenPeak(pcm[2*frame:2*frame+1]) >= threshold {
			onset = frame
			break
		}
	}
	// Allow one millisecond for MP3 ringing and crossing the amplitude threshold.
	if onset == -1 {
		t.Error("no tone onset crossed the threshold between 480 and 600 ms")
	} else if onset < 499*(rate/1000) || onset > 501*(rate/1000) {
		t.Errorf("want the tone onset within 1 ms of 500 ms, got %.3f ms", float64(onset)*1000/rate)
	}
}

func assertMP3ToneAnalysis(t *testing.T, source string, rate int) {
	t.Helper()
	result := runRecordingCommand(t, "analyze", source, "499", "510")
	view := readSignalAnalysis(t, result)
	assertAnalysisInterval(t, view, rate, 499*rate/1000, 510*rate/1000)
	if len(view.ChannelPeaks) == 0 || view.ChannelPeaks[0] == nil || *view.ChannelPeaks[0] < 0.3 {
		t.Errorf("analyzing %s at 499–510 ms must find the tone, got %s", source, result.body)
	}
}

func mp3WithLAMETrim(input []byte, tag, delay, padding int) []byte {
	result := bytes.Clone(input)
	result[tag+21] = byte(delay >> 4)
	result[tag+22] = byte(delay<<4 | padding>>8)
	result[tag+23] = byte(padding)
	// Recompute the LAME tag CRC so only the meaning of the trim is invalid.
	var crc uint16
	for _, value := range result[:tag+34] {
		crc ^= uint16(value)
		for range 8 {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xa001
			} else {
				crc >>= 1
			}
		}
	}
	binary.BigEndian.PutUint16(result[tag+34:tag+36], crc)
	return result
}
