package evals_test

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"testing"
)

func Test_CUE_029_PCMLayout(t *testing.T) {
	ready(t)
	before := run(t, "", "next")
	valid := wave(22050, 2, 70)
	wrongRate := bytes.Clone(valid)
	binary.LittleEndian.PutUint32(wrongRate[28:], 22050*2)
	// Move the complete fmt chunk behind data, preserving sizes and padding.
	reversed := bytes.Join([][]byte{valid[:12], valid[36:], valid[12:36]}, nil)
	for _, data := range [][]byte{wrongRate, reversed} {
		check(t, os.WriteFile("take.wav", data, 0600))
		for _, args := range [][]string{{"probe", "take.wav"}, {"import", "take", "take.wav"}} {
			got := run(t, "INVALID_AUDIO", args...)
			if _, ok := got["frames"]; ok {
				t.Fatal("reported frames for malformed WAV")
			}
			equal(t, run(t, "", "next"), before)
		}
	}
	check(t, os.WriteFile("take.wav", valid, 0600))
	receipt := run(t, "", "import", "take", "take.wav")
	equal(t, receipt["frames"], float64(70))
}

func Test_CUE_030_RecordingDirectory(t *testing.T) {
	ready(t)
	before := run(t, "", "next")
	for _, args := range [][]string{{"probe", "."}, {"import", "take", "."}} {
		got := run(t, "AUDIO_UNREADABLE", args...)
		problem := got["error"].(map[string]any)
		contains(t, strings.ToLower(field(t, problem, "hint")), "file")
		equal(t, run(t, "", "next"), before)
	}
}
