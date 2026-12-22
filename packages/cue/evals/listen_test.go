package evals_test

import (
	"encoding/binary"
	"fmt"
	"os"
	"testing"
)

const takeRef = "take:performance"

func ready(t *testing.T) result {
	withBrief(t)
	return run(t, "", "scene", script)
}

func take(t *testing.T, data []byte) result {
	ready(t)
	check(t, os.WriteFile("in.wav", data, 0600))
	return run(t, "", "import", "take", "in.wav")
}

func reviewArgs(start, end int) []any {
	return []any{"review", takeRef, fmt.Sprint(start), fmt.Sprint(end), "--out", "PATH"}
}

func Test_CUE_019_Take(t *testing.T) {
	for _, n := range []int{600, 96000} {
		before := ready(t)
		check(t, os.WriteFile("in.wav", []byte("wrong"), 0600))
		check(t, os.Mkdir("notes", 0700))
		t.Chdir("notes")
		check(t, os.WriteFile("in.wav", wave(8000, 1, n), 0600))
		probe := run(t, "", "probe", "in.wav")
		receipt := run(t, "", "--project", "..", "import", "take", "in.wav")
		changed(t, before, receipt)
		for k, v := range probe {
			equal(t, receipt[k], v)
		}
		equal(t, receipt["ref"], takeRef)
		equal(t, receipt["origin"], "external")
		check(t, os.Rename("in.wav", "away"))
		next := run(t, "", "next")
		sameVersion(t, next, receipt)
		equal(t, next["ref"], takeRef)
		equal(t, next["sha256"], receipt["sha256"])
		equal(t, next["stage"], "review")
		equal(t, next["coverage"], "unknown")
		equal(t, next["scene_id"], "dock")
		equal(t, next["cue_ids"], []any{"z", "b", "a"})
		equal(t, next["next_args"], reviewArgs(0, min(80000, n)))
	}
}

// Decode output chunk boundaries independently and compare interleaved PCM.
func checkAudio(t *testing.T, path string, channels, rate int, expected []byte) {
	t.Helper()
	info := run(t, "", "probe", path)
	equal(t, info["channels"], float64(channels))
	equal(t, info["sample_rate_hz"], float64(rate))
	data, err := os.ReadFile(path)
	check(t, err)
	for pos := 12; pos+8 <= len(data); {
		n := int(binary.LittleEndian.Uint32(data[pos+4:]))
		if string(data[pos:pos+4]) == "data" {
			equal(t, data[pos+8:pos+8+n], expected)
			return
		}
		pos += 8 + n + n%2
	}
	t.Fatal("no data chunk")
}

func Test_CUE_020_Excerpt(t *testing.T) {
	for _, channels := range []int{1, 2} {
		original := wave(16000, channels, 180000)
		receipt := take(t, original)
		check(t, os.WriteFile("in.wav", []byte("replacement"), 0600))
		check(t, os.Mkdir("notes", 0700))
		t.Chdir("notes")
		before := run(t, "", "next")
		got := run(t, "", "--project", "..", "review", takeRef, "17", "203", "--out", "excerpt.wav")
		sameVersion(t, got, receipt)
		equal(t, got["ref"], takeRef)
		equal(t, got["sha256"], receipt["sha256"])
		equal(t, got["stage"], "raw")
		field(t, got, "label")
		equal(t, got["start_frame"], float64(17))
		equal(t, got["end_frame"], float64(203))
		equal(t, got["path"], "excerpt.wav")
		equal(t, got["next_args"], reviewArgs(203, 160203))
		checkAudio(t, "excerpt.wav", channels, 16000, original[58+17*channels*2:58+203*channels*2])
		run(t, "", "review", takeRef, "179999", "180000", "--out", "last.wav")
		checkAudio(t, "last.wav", channels, 16000, original[len(original)-channels*2:])
		equal(t, run(t, "", "next"), before)
	}
}

func Test_CUE_021_ListenErrors(t *testing.T) {
	ready(t)
	initial := run(t, "", "next")
	for _, data := range [][]byte{nil, {}, wave(8000, 1, 0)} {
		code := "AUDIO_NOT_FOUND"
		if data != nil {
			check(t, os.WriteFile("file", data, 0600))
			code = "INVALID_AUDIO"
		}
		run(t, code, "import", "take", "file")
		equal(t, run(t, "", "next"), initial)
	}
	original := wave(8000, 1, 90000)
	take(t, original)
	before := run(t, "", "next")
	check(t, os.WriteFile("other", wave(48000, 2, 20), 0600))
	run(t, "TAKE_EXISTS", "import", "take", "other")
	for _, bounds := range [][2]string{{"1", "1"}, {"3", "2"}, {"x", "2"}, {"-1", "2"}, {"89999", "90001"}, {"0", "80001"}} {
		run(t, "INVALID_RANGE", "review", takeRef, bounds[0], bounds[1], "--out", "clip")
		if _, err := os.Stat("clip"); !os.IsNotExist(err) {
			t.Fatal("output created")
		}
		equal(t, run(t, "", "next"), before)
	}
	check(t, os.WriteFile("clip", []byte("keep"), 0600))
	run(t, "OUTPUT_EXISTS", "review", takeRef, "0", "10", "--out", "clip")
	data, err := os.ReadFile("clip")
	check(t, err)
	equal(t, string(data), "keep")
	equal(t, run(t, "", "next"), before)
	run(t, "", "review", takeRef, "0", "10", "--out", "ok.wav")
	checkAudio(t, "ok.wav", 1, 8000, original[58:78])
}
