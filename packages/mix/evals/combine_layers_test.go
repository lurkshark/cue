package evals

import (
	"bytes"
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/lurkshark/cue/packages/mix"
)

func mixFrameAtMS(ms int64) int64 { return ms * (mix.WorkingRate / 1000) }

func mixIntervalMS(start, end int64) mix.FrameInterval {
	return mix.FrameInterval{Start: mixFrameAtMS(start), End: mixFrameAtMS(end)}
}

func Test_MIX_024_SpeechUsesDryChannelRMSIn20MSWindows(t *testing.T) {
	const window = mix.WorkingRate / 50
	frames := slices.Repeat([]mix.Frame{{103, -103}}, 30*window+3)
	// 103 PCM units are below -50 dBFS, while 104 is above it.
	for i := window; i < 2*window; i++ {
		frames[i] = mix.Frame{0, 104}
	}
	clear(frames[2*window : 3*window])
	frames[2*window] = mix.Frame{1500, 0} // Peak is loud, full-window RMS stays below threshold.
	for i := 27 * window; i < 28*window; i++ {
		frames[i] = mix.Frame{-104, 104} // The stereo average is exactly zero.
	}
	frames[28*window] = mix.Frame{4000, 0} // This impulse takes RMS over the threshold.
	for i := 30 * window; i < len(frames); i++ {
		frames[i] = mix.Frame{104, 0}
	}
	dialogue := mixSource(t, "speech", frames)
	got, err := mix.SpeechIntervals(dialogue, mix.ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := []mix.FrameInterval{mixIntervalMS(20, 40), {Start: mixFrameAtMS(540), End: 30*window + 3}}
	if !slices.Equal(got, want) {
		t.Errorf("activity = %v, want %v", got, want)
	}

	dialogue = mixSource(t, "faded speech", slices.Repeat([]mix.Frame{{160, 160}}, window))
	got, err = mix.SpeechIntervals(dialogue, mix.ReadOptions{})
	if err != nil || !slices.Equal(got, []mix.FrameInterval{mixIntervalMS(0, 20)}) {
		t.Fatalf("activity before boundary fade = %v, %v", got, err)
	}
	faded, err := dialogue.Fade(window, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err = mix.SpeechIntervals(faded, mix.ReadOptions{})
	if err != nil || len(got) != 0 {
		t.Errorf("activity after boundary fade = %v, %v, want no activity", got, err)
	}
}

func Test_MIX_024_DuckingJoinsShortBreaksAndKeepsStrongerRamp(t *testing.T) {
	const duration = 1720
	baseFrames := slices.Repeat([]mix.Frame{{11, -19}}, int(mixFrameAtMS(duration)))
	speech := []mix.FrameInterval{mixIntervalMS(200, 220), mixIntervalMS(700, 720), mixIntervalMS(1220, 1240)}
	for _, interval := range speech {
		for i := interval.Start; i < interval.End; i++ {
			baseFrames[i] = mix.Frame{1000, -1000}
		}
	}
	base := mixSource(t, "dry dialogue", baseFrames)
	intervals, err := mix.SpeechIntervals(base, mix.ReadOptions{})
	if err != nil || !slices.Equal(intervals, []mix.FrameInterval{mixIntervalMS(200, 720), speech[2]}) {
		t.Fatalf("detected intervals = %v, %v, want the 480 ms break joined and the 500 ms break retained", intervals, err)
	}
	duck := mixSource(t, "ducked ambience", slices.Repeat([]mix.Frame{{10000, -12000}}, len(baseFrames)))
	plain := mixSource(t, "other sound", slices.Repeat([]mix.Frame{{1700, 3200}}, len(baseFrames)))
	value := combine(t, base, mix.PlacedSound{Value: duck, Ducking: &mix.Ducking{GainDB: 20 * math.Log10(0.25), Speech: speech}},
		mix.PlacedSound{Value: plain, Ducking: &mix.Ducking{Speech: speech}})
	for _, probe := range []struct {
		ms   int64
		gain float64
	}{
		{79, 1}, {80, 1}, {110, 0.8125}, {140, 0.625}, {170, 0.4375}, {200, 0.25},
		{220, 0.25}, {500, 0.25}, {699, 0.25}, {720, 0.25}, {820, 0.4375}, {920, 0.625},
		{1104, 0.97}, {1105, 0.96875}, {1120, 0.875}, {1220, 0.25}, {1240, 0.25}, {1440, 0.625}, {1640, 1},
	} {
		at := mixFrameAtMS(probe.ms)
		want := mix.Frame{baseFrames[at][0] + 1700 + int16(math.Round(10000*probe.gain)), baseFrames[at][1] + 3200 + int16(math.Round(-12000*probe.gain))}
		got := read(t, value, at, at+1, mix.ReadOptions{})
		assertFrames(t, got, []mix.Frame{want}, at)
	}
	if _, err := mix.Mix(base, []mix.PlacedSound{{Value: duck, Ducking: &mix.Ducking{GainDB: 1, Speech: speech}}}); !errors.Is(err, mix.ErrInvalidRange) {
		t.Errorf("positive ducking gain got %v, want invalid range", err)
	}
}

func Test_MIX_024_DuckingWithLessThan120MSOfLead(t *testing.T) {
	base := mixSilence(t, mixFrameAtMS(200))
	value := combine(t, base, mix.PlacedSound{
		Value: mixSource(t, "near onset", slices.Repeat([]mix.Frame{{8000, 8000}}, int(base.Frames()))),
		Start: mixFrameAtMS(10), Ducking: &mix.Ducking{GainDB: 20 * math.Log10(0.5), Speech: []mix.FrameInterval{mixIntervalMS(60, 80)}},
	})
	at := mixFrameAtMS(30)
	assertFrames(t, read(t, value, at, at+1, mix.ReadOptions{}), []mix.Frame{{6000, 6000}}, at)
	at = mixFrameAtMS(60)
	assertFrames(t, read(t, value, at, at+1, mix.ReadOptions{}), []mix.Frame{{4000, 4000}}, at)
}

func readStems(t *testing.T, base mix.Value, groups []mix.StemGroup, options mix.StemOptions) mix.StemSet {
	t.Helper()
	stems, err := mix.Stems(base, groups, options)
	if err != nil {
		t.Fatalf("Stems: %v", err)
	}
	return stems
}

func Test_MIX_025_StemsUseOneClockAndOnePCM16Sum(t *testing.T) {
	base := mixSource(t, "dialogue", []mix.Frame{{201, -301}, {202, -302}, {203, -303}, {204, -304}})
	quiet := mixSource(t, "quiet effects", []mix.Frame{{1, -1}, {1, -1}, {1, -1}})
	bed := mixSource(t, "bed", []mix.Frame{{37, 41}, {99, 101}, {47, 53}, {59, 61}})
	gain := 20 * math.Log10(0.6) // Each quiet group rounds to +/-1, while 0.6+0.6 rounds to 1.
	options := mix.StemOptions{BaseGroup: "dialogue", UnscoredGroups: []string{"dialogue", "effects", "room"}}
	stems := readStems(t, base, []mix.StemGroup{
		{Name: "dialogue"}, {Name: "effects", Sounds: []mix.PlacedSound{{Value: quiet, Start: 1, GainDB: gain}}},
		{Name: "room", Sounds: []mix.PlacedSound{{Value: quiet, Start: 1, GainDB: gain, SuppressBase: &mix.FrameInterval{Start: 2, End: 3}}}},
		{Name: "bed", Sounds: []mix.PlacedSound{{Value: bed, Start: 2}}}, {Name: "empty"},
	}, options)
	const length = 6
	wantGroups := map[string][]mix.Frame{
		"dialogue": {{201, -301}, {202, -302}, {}, {204, -304}, {}, {}},
		"effects":  {{}, {1, -1}, {1, -1}, {1, -1}, {}, {}},
		"room":     {{}, {1, -1}, {1, -1}, {1, -1}, {}, {}},
		"bed":      {{}, {}, {37, 41}, {99, 101}, {47, 53}, {59, 61}},
		"empty":    make([]mix.Frame, length),
	}
	if len(stems.Groups) != len(wantGroups) {
		t.Fatalf("got %d stem groups, want %d", len(stems.Groups), len(wantGroups))
	}
	whole, unscored := make([]mix.Frame, length), make([]mix.Frame, length)
	for name, want := range wantGroups {
		group, found := stems.Groups[name]
		if !found || group.Frames() != length {
			t.Fatalf("group %q found = %t, frames = %d, want %d", name, found, group.Frames(), length)
		}
		got := read(t, group, 0, length, mix.ReadOptions{})
		assertFrames(t, got, want, 0)
		for i, pair := range got {
			for ch, sample := range pair {
				whole[i][ch] += sample
				if slices.Contains(options.UnscoredGroups, name) {
					unscored[i][ch] += sample
				}
			}
		}
	}
	for _, check := range []struct {
		name  string
		value mix.Value
		want  []mix.Frame
	}{{"whole", stems.Whole, whole}, {"unscored", stems.Unscored, unscored}} {
		t.Run(check.name, func(t *testing.T) {
			assertFrames(t, read(t, check.value, 0, check.value.Frames(), mix.ReadOptions{}), check.want, 0)
			assertFrames(t, read(t, check.value, 1, length, mix.ReadOptions{}), check.want[1:], 1)
			var out bytes.Buffer
			if err := mix.WriteWAV(&out, check.value, mix.ReadOptions{}); err != nil {
				t.Fatal(err)
			}
			got := writtenPCM(t, out.Bytes(), mix.WorkingRate, 2)
			want := writtenPCM(t, wave(mix.WorkingRate, 2, check.want), mix.WorkingRate, 2)
			if !bytes.Equal(got, want) {
				t.Errorf("written PCM = %v, want group sum %v", got, want)
			}
		})
	}
}

func Test_MIX_025_RejectsOverflowInGroupsUnscoredAndWhole(t *testing.T) {
	base := mixSource(t, "dialogue", []mix.Frame{{20000, -20000}})
	loud := mixSource(t, "doubled sound", []mix.Frame{{12768, -12769}})
	undo := mixSource(t, "opposite polarity", []mix.Frame{{-12768, 12769}})
	for _, tc := range []struct {
		name     string
		effects  []mix.PlacedSound
		bed      []mix.PlacedSound
		unscored []string
		which    func(mix.StemSet) mix.Value
	}{
		{"group", []mix.PlacedSound{{Value: base}, {Value: loud}}, nil, []string{"dialogue"}, func(s mix.StemSet) mix.Value { return s.Groups["effects"] }},
		{"unscored", []mix.PlacedSound{{Value: loud}}, []mix.PlacedSound{{Value: undo}}, []string{"dialogue", "effects"}, func(s mix.StemSet) mix.Value { return s.Unscored }},
		{"whole", nil, []mix.PlacedSound{{Value: loud}}, []string{"dialogue"}, func(s mix.StemSet) mix.Value { return s.Whole }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groups := []mix.StemGroup{{Name: "dialogue"}, {Name: "effects", Sounds: tc.effects}, {Name: "bed", Sounds: tc.bed}}
			stems := readStems(t, base, groups, mix.StemOptions{BaseGroup: "dialogue", UnscoredGroups: tc.unscored})
			if err := tc.which(stems).Read(0, make([]mix.Frame, 1), mix.ReadOptions{}); !errors.Is(err, mix.ErrMixOverload) {
				t.Errorf("reading overflowing %s got %v, want mix overload", tc.name, err)
			}
			if err := mix.WriteWAV(&bytes.Buffer{}, stems.Whole, mix.ReadOptions{}); !errors.Is(err, mix.ErrMixOverload) {
				t.Errorf("writing whole with overflowing %s got %v, want mix overload", tc.name, err)
			}
		})
	}
	boundary := mixSource(t, "PCM boundary", []mix.Frame{{12767, -12768}})
	groups := []mix.StemGroup{{Name: "dialogue"}, {Name: "effects", Sounds: []mix.PlacedSound{{Value: boundary}}}}
	stems := readStems(t, base, groups, mix.StemOptions{BaseGroup: "dialogue", UnscoredGroups: []string{"dialogue", "effects"}})
	assertFrames(t, read(t, stems.Whole, 0, 1, mix.ReadOptions{}), []mix.Frame{{32767, -32768}}, 0)
}
