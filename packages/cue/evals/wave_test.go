package evals_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func wave(rate, channels, frames int) []byte {
	var b bytes.Buffer
	b.WriteString("RIFF....WAVE")
	put := func(n int) { b.Write(binary.LittleEndian.AppendUint32(nil, uint32(n))) }
	b.WriteString("fmt ")
	put(16)
	put(1 | channels<<16)
	put(rate)
	put(rate * channels * 2)
	put(channels*2 | 16<<16)
	b.WriteString("JUNK")
	put(5)
	b.WriteString("data!\x00")
	b.WriteString("data")
	put(frames * channels * 2)
	for i := 0; i < frames*channels; i++ {
		b.Write(binary.LittleEndian.AppendUint16(nil, uint16(i*137)))
	}
	binary.LittleEndian.PutUint32(b.Bytes()[4:], uint32(b.Len()-8))
	return b.Bytes()
}

func assertProbe(t *testing.T, path string, data []byte, rate, channels, frames, ms int) {
	t.Helper()
	got := run(t, "", "probe", path)
	equal(t, got["sample_rate_hz"], float64(rate))
	equal(t, got["channels"], float64(channels))
	equal(t, got["frames"], float64(frames))
	equal(t, got["duration_ms"], float64(ms))
	equal(t, got["sha256"], fmt.Sprintf("%x", sha256.Sum256(data)))
	for key, value := range got {
		if _, array := value.([]any); array || key == "audio" || key == "samples" || key == "data" {
			t.Fatalf("unexpected audio payload in %s", key)
		}
	}
	if len(fmt.Sprint(got)) > len(data) {
		t.Fatal("response large enough to contain the encoded recording")
	}
}

func Test_CUE_009_Probe(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		rate, channels, frames, ms int
	}{
		{"signal.wav", 48000, 2, 153601, 3201},
		{"room.wav", 24000, 1, 24000, 1000},
	} {
		path := filepath.Join("..", "..", "..", "testdata", "first-listen", tc.name)
		data, err := os.ReadFile(path)
		check(t, err)
		assertProbe(t, path, data, tc.rate, tc.channels, tc.frames, tc.ms)
	}
	t.Chdir(t.TempDir())
	for _, channels := range []int{1, 2} {
		data := wave(44100, channels, 442)
		check(t, os.WriteFile("variant.wav", data, 0600))
		assertProbe(t, "variant.wav", data, 44100, channels, 442, 11)
	}
}

func snapshot(t *testing.T) map[string]string {
	contents := map[string]string{}
	check(t, filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		contents[path] = "directory"
		if !d.IsDir() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			contents[path] = fmt.Sprintf("%x", sha256.Sum256(data))
		}
		return nil
	}))
	return contents
}

func Test_CUE_010_Independent(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, inside := range []bool{false, true} {
		if inside {
			run(t, "", "init", "play")
			check(t, os.WriteFile("play/.cue/project.json", []byte("{"), 0600))
			check(t, os.WriteFile("play/take", []byte("wrong file"), 0600))
			check(t, os.Mkdir("play/notes", 0700))
			t.Chdir("play/notes")
		}
		data := wave(8000, 1, 240)
		check(t, os.WriteFile("take", data, 0600))
		before := snapshot(t)
		assertProbe(t, "take", data, 8000, 1, 240, 30)
		equal(t, snapshot(t), before)
		if inside {
			marker, err := os.ReadFile("../.cue/project.json")
			check(t, err)
			equal(t, string(marker), "{")
		}
	}
}

func Test_CUE_011_Invalid(t *testing.T) {
	t.Chdir(t.TempDir())
	valid := wave(48000, 2, 16)
	partial := bytes.Clone(valid[:len(valid)-2])
	binary.LittleEndian.PutUint32(partial[4:], uint32(len(partial)-8))
	binary.LittleEndian.PutUint32(partial[54:], 62)
	oversized := bytes.Clone(valid)
	binary.LittleEndian.PutUint32(oversized[54:], 68)
	for name, data := range map[string][]byte{"missing": nil, "truncated": valid[:len(valid)-4], "partial": partial, "declared": oversized, "other": []byte("unrelated")} {
		code := "AUDIO_NOT_FOUND"
		if data != nil {
			check(t, os.WriteFile(name, data, 0600))
			code = "INVALID_AUDIO"
		}
		got := run(t, code, "probe", name)
		if _, ok := got["frames"]; ok {
			t.Fatalf("reported frames for %s", name)
		}
	}
}
