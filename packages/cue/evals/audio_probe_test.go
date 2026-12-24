package evals_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func Test_CUE_020_ProbePCM16WAV(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	const pcmTolerance = 1e-9

	mono := make([]int16, 23)
	mono[22] = -32768
	stereo := []int16{1000, -1000, -15000, 15000, 32767, -32768}
	fmtChunk, dataChunk := pcm16Chunks(44100, 2, stereo)
	for _, tc := range []struct {
		name string
		wav  []byte
		want probeFacts
	}{
		{"mono.wav", pcm16WAV(22050, 1, mono), probeFacts{22050, 1, 23, 2, 1, 1}},
		{"stereo.wav", riffWAV(fmtChunk, dataChunk), probeFacts{44100, 2, 3, 1, 1, 1.0 / 65536}},
		{"ancillary.wav", riffWAV(
			wavChunk{"JUNK", []byte{9, 8, 7}}, fmtChunk,
			wavChunk{"note", []byte("odd")}, dataChunk, wavChunk{"JUNK", []byte{5}},
		), probeFacts{44100, 2, 3, 1, 1, 1.0 / 65536}},
		{"silence.wav", pcm16WAV(44100, 2, make([]int16, len(stereo))), probeFacts{44100, 2, 3, 1, 0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireOK(t, os.WriteFile(tc.name, tc.wav, 0o644))
			before := snapshotTree(t, root)
			assertProbe(t, tc.name, tc.wav, tc.want, pcmTolerance)
			assertTree(t, root, before)
		})
	}
}

func Test_CUE_021_ProbeLongStereoMP3FromCaller(t *testing.T) {
	relay, err := os.ReadFile("../../../testdata/radio/relay.mp3")
	requireOK(t, err)
	// 1,500 silent frames put the relay tones 36 seconds into the stream.
	long := append(bytes.Repeat(silentMP3Frame(false), 1500), relay...)
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	assertFailure(t, "INVALID_PROJECT", "next")
	const name = "long take.mp3"
	writeStory(t, name, "Invalid competing input in the enclosing project.")
	caller := filepath.Join(root, "recordings")
	requireOK(t, os.Mkdir(caller, 0o755))
	path := filepath.Join(caller, name)
	requireOK(t, os.WriteFile(path, long, 0o644))
	t.Chdir(caller)
	before := snapshotTree(t, root)

	// The 127 relay frames have unequal channels. Their decoded downmix peak
	// differs from either channel's peak. Allow small decoder rounding differences.
	assertProbe(t, name, long, probeFacts{48000, 2, (1500 + 127) * 1152, 39048, 0.407, 0.335}, 0.005)
	assertTree(t, root, before)
}

func Test_CUE_021_ProbeMonoMP3WithoutProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	mono := bytes.Repeat(silentMP3Frame(true), 4)
	path := filepath.Join(root, "mono.mp3")
	requireOK(t, os.WriteFile(path, mono, 0o644))
	before := snapshotTree(t, root)
	assertProbe(t, path, mono, probeFacts{48000, 1, 4 * 1152, 96, 0, 0}, 0)
	assertTree(t, root, before)
}

func Test_CUE_021_ProbeHelpBypassesProjectDiscovery(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	initProject(t, ".")
	writeStory(t, projectMarker, "{broken")
	before := snapshotTree(t, root)
	rootHelp := runCommand(t, "help")
	assertWorkflowGuidance(t, rootHelp.body, `\bprobe\s+<?FILE\b`)
	topic := runCommand(t, "help", "probe")
	assertEquivalentWorkflowResults(t, topic, runCommand(t, "probe", "--help"))
	assertWorkflowGuidance(t, topic.body, `\bprobe\s+<?FILE\b`)
	assertWorkflowGuidance(t, topic.body, `\bprobe\s+[^\r\n<>]+\.(?:wav|mp3)\b`)
	assertTree(t, root, before)
}

func Test_CUE_022_ProbeRejectsInvalidInputsWithoutChanges(t *testing.T) {
	root, _ := interviewProject(t)
	complete := pcm16WAV(48000, 2, []int16{1000, 2000, 3000, 4000})
	for name, data := range map[string][]byte{
		"notes.txt":     []byte("A log of the final program.\n"),
		"truncated.wav": complete[:len(complete)-4],
		// The file contains all declared bytes, but ends halfway through a stereo frame.
		"partial.wav": pcm16WAV(48000, 2, []int16{1000, 2000, 3000}),
		// A recognizable MP3 header followed by too few bytes to decode a frame.
		"broken.mp3": silentMP3Frame(false)[:20],
	} {
		requireOK(t, os.WriteFile(name, data, 0o644))
	}
	before := snapshotTree(t, root)
	codes := make(map[string]string)
	const repairHint = `(?i)\b(complete|intact|valid|copy|re[- ]?encod\w*|re[- ]?export\w*|re[- ]?record\w*|replace\w*|save\w*|download\w*|convert\w*|trim|remove)\b`
	for _, tc := range []struct{ name, path, hint string }{
		{"missing file", "missing.wav", `(?i)\b(path|file|exists?|locate)\b`},
		{"unsupported format", "notes.txt", `(?i)\b(wav|mp3|pcm16|format|convert|export)\b`},
		{"truncated PCM", "truncated.wav", repairHint},
		{"partial frame", "partial.wav", repairHint},
		{"undecodable stream", "broken.mp3", repairHint},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runCommand(t, "probe", tc.path)
			assertInterviewRejection(t, result)
			var diagnostic struct{ Error struct{ Hint string } }
			requireOK(t, json.Unmarshal(result.body, &diagnostic))
			if result.Error.Code == "USAGE" || !regexp.MustCompile(tc.hint).MatchString(diagnostic.Error.Hint) {
				t.Errorf("%s needs a corrective probe diagnostic, got %s", tc.name, result.body)
			}
			if previous, ok := codes[result.Error.Code]; ok {
				t.Errorf("%s and %s share the failure code %q", previous, tc.name, result.Error.Code)
			}
			codes[result.Error.Code] = tc.name

			var fields map[string]json.RawMessage
			requireOK(t, json.Unmarshal(result.body, &fields))
			for _, field := range []string{"sample_rate", "channels", "frames", "duration_ms", "digest", "peak", "downmixed_peak"} {
				if _, ok := fields[field]; ok {
					t.Errorf("failure returned successful metadata field %q in %s", field, result.body)
				}
			}
			assertTree(t, root, before)
		})
	}
}

type probeFacts struct {
	sampleRate, channels, frames, durationMS int
	peak, downmixedPeak                      float64
}

func assertProbe(t *testing.T, path string, input []byte, want probeFacts, tolerance float64) {
	t.Helper()
	result := runCommand(t, "probe", path)
	if result.status != 0 || result.Error.Code != "" {
		t.Fatalf("probe %q must succeed, got status %d and %s", path, result.status, result.body)
	}
	var got struct {
		SampleRate    int      `json:"sample_rate"`
		Channels      int      `json:"channels"`
		Frames        int      `json:"frames"`
		DurationMS    int      `json:"duration_ms"`
		Digest        string   `json:"digest"`
		Peak          *float64 `json:"peak"`
		DownmixedPeak *float64 `json:"downmixed_peak"`
	}
	requireOK(t, json.Unmarshal(result.body, &got))
	if got.SampleRate != want.sampleRate || got.Channels != want.channels || got.Frames != want.frames || got.DurationMS != want.durationMS {
		t.Errorf("want %d Hz, %d channels, %d frames per channel and %d ms, got %s", want.sampleRate, want.channels, want.frames, want.durationMS, result.body)
	}
	if digest := fmt.Sprintf("%x", sha256.Sum256(input)); got.Digest != digest {
		t.Errorf("digest = %q, want file-byte SHA-256 %q", got.Digest, digest)
	}
	if got.Peak == nil || got.DownmixedPeak == nil || math.Abs(*got.Peak-want.peak) > tolerance || math.Abs(*got.DownmixedPeak-want.downmixedPeak) > tolerance {
		t.Errorf("want peak %.8f and downmixed peak %.8f within %g, got %s", want.peak, want.downmixedPeak, tolerance, result.body)
	}
	var fields map[string]json.RawMessage
	requireOK(t, json.Unmarshal(result.body, &fields))
	for name := range fields {
		switch strings.ToLower(name) {
		case "samples", "pcm", "audio", "audio_url":
			t.Errorf("probe returned audio in field %q", name)
		}
	}
}

type wavChunk struct {
	id   string
	body []byte
}

func riffWAV(chunks ...wavChunk) []byte {
	wav := append([]byte("RIFF\x00\x00\x00\x00"), "WAVE"...)
	for _, chunk := range chunks {
		wav = append(wav, chunk.id...)
		wav = binary.LittleEndian.AppendUint32(wav, uint32(len(chunk.body)))
		wav = append(wav, chunk.body...)
		if len(chunk.body)%2 != 0 {
			wav = append(wav, 0)
		}
	}
	binary.LittleEndian.PutUint32(wav[4:8], uint32(len(wav)-8))
	return wav
}

func pcm16WAV(rate uint32, channels uint16, samples []int16) []byte {
	format, data := pcm16Chunks(rate, channels, samples)
	return riffWAV(format, data)
}

func pcm16Chunks(rate uint32, channels uint16, samples []int16) (wavChunk, wavChunk) {
	align := 2 * channels
	format := binary.LittleEndian.AppendUint16(nil, 1) // PCM format tag.
	format = binary.LittleEndian.AppendUint16(format, channels)
	format = binary.LittleEndian.AppendUint32(format, rate)
	format = binary.LittleEndian.AppendUint32(format, rate*uint32(align))
	format = binary.LittleEndian.AppendUint16(format, align)
	format = binary.LittleEndian.AppendUint16(format, 16)
	data := make([]byte, 0, 2*len(samples))
	for _, sample := range samples {
		data = binary.LittleEndian.AppendUint16(data, uint16(sample))
	}
	return wavChunk{"fmt ", format}, wavChunk{"data", data}
}

func silentMP3Frame(mono bool) []byte {
	// MPEG-1 Layer III, 96 kbps, 48 kHz, no CRC or padding. Zero side
	// information declares no coded coefficients, yielding 1,152 silent frames.
	frame := make([]byte, 288)
	copy(frame, []byte{0xff, 0xfb, 0x74, 0x00})
	if mono {
		frame[3] = 0xc0
	}
	return frame
}
