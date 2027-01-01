package evals

import (
	"bytes"
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/lurkshark/cue/packages/mix"
)

func fillFrames(pcm []mix.Frame, start, end int64, frame mix.Frame) {
	for i := start; i < end; i++ {
		pcm[i] = frame
	}
}

func Test_MIX_033_LevelsAndQuietSpansUseExactSelectedFrames(t *testing.T) {
	const hop = mix.WorkingRate / 100
	start := msFrames(1000) + 17
	end := start + 9*hop + 13
	pcm := make([]mix.Frame, end+73)
	pcm[start-1], pcm[end] = mix.Frame{32767, 32767}, mix.Frame{-32768, -32768}
	fillFrames(pcm, start, start+2*hop, mix.Frame{90, -90})
	fillFrames(pcm, start+2*hop, start+5*hop, mix.Frame{0, 120})
	fillFrames(pcm, start+5*hop, start+7*hop, mix.Frame{8192, -8192})
	fillFrames(pcm, start+7*hop, start+9*hop, mix.Frame{8192, 4096})
	value := mixSource(t, "selected stereo levels", pcm)
	selection := mix.FrameInterval{Start: start, End: end}
	got, err := mix.Analyze(value, &selection, mix.ReadOptions{})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if got.FrameInterval != selection {
		t.Errorf("analyzed interval %+v, want %+v", got.FrameInterval, selection)
	}
	wantPeaks := []float64{0.25, 0.25}
	if !slices.Equal(got.Channels, wantPeaks) || got.Mono != 0.1875 {
		t.Errorf("channel peaks %v and mono peak %g, want %v and 0.1875", got.Channels, got.Mono, wantPeaks)
	}
	wantRMS := math.Sqrt((3*hop*math.Pow(60.0/32768, 2) + 2*hop*math.Pow(0.1875, 2)) / float64(end-start))
	if !finite(got.RMS) || math.Abs(got.RMS-wantRMS) > 1e-12 {
		t.Errorf("equal-weight mono RMS = %.12g, want %.12g", got.RMS, wantRMS)
	}
	quiet := []mix.FrameInterval{{Start: start, End: start + 2*hop}, {Start: end - 13, End: end}}
	if !slices.Equal(got.QuietSpans, quiet) {
		t.Errorf("quiet spans = %+v, want %+v", got.QuietSpans, quiet)
	}
}

func Test_MIX_033_SilentSubrangeReportsFiniteLevels(t *testing.T) {
	value := mixSilence(t, msFrames(1700))
	selection := mix.FrameInterval{Start: 34223, End: 35021}
	got, err := mix.Analyze(value, &selection, mix.ReadOptions{})
	if err != nil {
		t.Fatalf("Analyze silence: %v", err)
	}
	if got.RMS != 0 || got.Mono != 0 {
		t.Errorf("silent levels = RMS %g, mono peak %g, want finite zero values", got.RMS, got.Mono)
	}
	for i, peak := range got.Channels {
		if peak != 0 {
			t.Errorf("silent channel %d peak = %g, want finite zero", i, peak)
		}
	}
	if !slices.Equal(got.QuietSpans, []mix.FrameInterval{selection}) {
		t.Errorf("silent spans = %+v, want entire selected range %+v", got.QuietSpans, selection)
	}
	if len(got.Events) != 0 || len(got.Endings) != 0 {
		t.Errorf("silence gave audible candidates: events %+v, endings %+v", got.Events, got.Endings)
	}
}

func Test_MIX_033_AudibleEventsAndEndingsBridgeTheirOwnGaps(t *testing.T) {
	start := msFrames(200) + 13
	end := start + msFrames(1258) + 1
	pcm := make([]mix.Frame, end+msFrames(50))
	in := func(first, last int64) mix.FrameInterval {
		return mix.FrameInterval{Start: start + msFrames(first), End: start + msFrames(last)}
	}
	for _, span := range []mix.FrameInterval{in(50, 580), in(610, 710), in(750, 810), in(960, 1080), in(1240, 1270)} {
		fillFrames(pcm, span.Start, span.End, mix.Frame{300, -150})
	}
	value := mixSource(t, "audible runs and gaps", pcm)
	selection := mix.FrameInterval{Start: start, End: end}
	got, err := mix.Analyze(value, &selection, mix.ReadOptions{})
	if err != nil {
		t.Fatalf("Analyze events: %v", err)
	}
	tail := mix.FrameInterval{Start: in(1240, 1240).Start, End: end}
	events := []mix.FrameInterval{in(50, 710), in(750, 810), in(960, 1080), tail}
	if !slices.Equal(got.Events, events) {
		t.Errorf("events = %+v, want %+v", got.Events, events)
	}
	endings := []mix.FrameInterval{in(630, 1080), tail}
	if !slices.Equal(got.Endings, endings) {
		t.Errorf("endings = %+v, want %+v", got.Endings, endings)
	}
}

func Test_MIX_034_SustainedTonesReportTimePitchAndStrength(t *testing.T) {
	start := msFrames(250) + 17
	end := start + msFrames(1040)
	pcm := make([]mix.Frame, end+msFrames(30))
	tone := func(first, last int64, dominant float64, channel int) {
		for i := start + msFrames(first); i < start+msFrames(last); i++ {
			pcm[i][channel] = sineFrame(int(i), dominant, 6000)
			pcm[i][1-channel] = sineFrame(int(i), 1670, 1700)
		}
	}
	tone(80, 320, 971, 0)
	tone(480, 760, 639, 1)
	tone(960, 1000, 1320, 0) // A 40 ms tone is too brief to be sustained.
	for i := start + msFrames(800); i < start+msFrames(920); i++ {
		// Equal-energy, well-separated frequencies have no dominant peak.
		for _, frequency := range []float64{271, 739, 1391, 1933} {
			pcm[i][0] += sineFrame(int(i), frequency, 2100)
		}
	}
	value := mixSource(t, "sustained and brief tones", pcm)
	selection := mix.FrameInterval{Start: start, End: end}
	got, err := mix.Analyze(value, &selection, mix.ReadOptions{})
	if err != nil {
		t.Fatalf("Analyze tones: %v", err)
	}
	want := []struct{ first, last, hz int64 }{{80, 320, 971}, {480, 760, 639}}
	if len(got.Tones) != len(want) {
		t.Fatalf("tones = %+v, want two sustained tones in chronological order", got.Tones)
	}
	for i, tone := range got.Tones {
		expected := want[i]
		if !finite(tone.FrequencyHz) || math.Abs(tone.FrequencyHz-float64(expected.hz)) > 0.03*float64(expected.hz) {
			t.Errorf("tone %d frequency = %g Hz, want within 3 percent of %d Hz", i, tone.FrequencyHz, expected.hz)
		}
		if absFrames(tone.Start-(start+msFrames(expected.first))) > msFrames(40) ||
			absFrames(tone.End-(start+msFrames(expected.last))) > msFrames(40) || tone.End <= tone.Start {
			t.Errorf("tone %d interval = %+v, want the sustained segment from %d to %d", i, tone.FrameInterval, start+msFrames(expected.first), start+msFrames(expected.last))
		}
		if !finite(tone.Concentration) || tone.Concentration < 0.75 || tone.Concentration > 1.000001 {
			t.Errorf("tone %d concentration = %g, want at least 0.75 and at most 1", i, tone.Concentration)
		}
	}
}

func absFrames(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func Test_MIX_034_RingingStrikeGroupsNearbyRisesAndSilenceHasNoHits(t *testing.T) {
	start := msFrames(120)
	end := start + msFrames(480)
	pcm := make([]mix.Frame, end)
	block := func(first, last int64, amplitude int16) {
		fillFrames(pcm, start+msFrames(first), start+msFrames(last), mix.Frame{0, amplitude})
	}
	// This first rise exceeds 12 dB from the noise floor but stays below -40 dBFS.
	block(30, 40, 280)
	// The ringing strike has two independently sharp rises 50 ms apart.
	block(70, 100, 200)
	block(100, 110, 5000)
	block(110, 150, 200)
	block(150, 160, 8500)
	block(160, 230, 190)
	// A loud change under 12 dB over the preceding 30 ms is not an attack.
	block(300, 310, 280)
	block(310, 320, 700)
	block(320, 360, 1400)
	// This change rises at least 12 dB over the same recent baseline.
	block(360, 370, 6500)
	block(370, 390, 1000)
	value := mixSource(t, "ringing strike and separate onset", pcm)
	selection := mix.FrameInterval{Start: start, End: end}
	got, err := mix.Analyze(value, &selection, mix.ReadOptions{})
	if err != nil {
		t.Fatalf("Analyze attacks: %v", err)
	}
	wantTime := []int64{start + msFrames(100), start + msFrames(360)}
	wantRise := []float64{20 * math.Log10(5000.0/200), 20 * math.Log10(6500.0/1400)}
	if len(got.Attacks) != len(wantTime) {
		t.Fatalf("attacks = %+v, want one grouped strike and a later attack", got.Attacks)
	}
	for i, attack := range got.Attacks {
		if attack.Frame != wantTime[i] || !finite(attack.RiseDB) || math.Abs(attack.RiseDB-wantRise[i]) > 0.1 {
			t.Errorf("attack %d = %+v, want frame %d and rise %.2f dB", i, attack, wantTime[i], wantRise[i])
		}
	}
	silent, err := mix.Analyze(value, &mix.FrameInterval{Start: start + msFrames(40), End: start + msFrames(95)}, mix.ReadOptions{})
	if err != nil {
		t.Fatalf("Analyze silent range: %v", err)
	}
	if len(silent.Attacks) != 0 || len(silent.Tones) != 0 {
		t.Errorf("silent range reported attacks %+v and tones %+v", silent.Attacks, silent.Tones)
	}
}

func Test_MIX_036_WindowsKeepOverlapAndLastFrame(t *testing.T) {
	for _, test := range []struct {
		name                    string
		frames, length, overlap int64
		want                    []mix.FrameInterval
	}{
		{"partial final window", 21, 8, 3, []mix.FrameInterval{{Start: 0, End: 8}, {Start: 5, End: 13}, {Start: 10, End: 18}, {Start: 15, End: 21}}},
		{"exact final window", 23, 8, 3, []mix.FrameInterval{{Start: 0, End: 8}, {Start: 5, End: 13}, {Start: 10, End: 18}, {Start: 15, End: 23}}},
		{"last frame alone", 13, 4, 0, []mix.FrameInterval{{Start: 0, End: 4}, {Start: 4, End: 8}, {Start: 8, End: 12}, {Start: 12, End: 13}}},
		{"short value", 6, 11, 4, []mix.FrameInterval{{Start: 0, End: 6}}},
		{"empty value", 0, 8, 2, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			value := mixSilence(t, test.frames)
			got, err := mix.Windows(value, test.length, test.overlap)
			if err != nil {
				t.Fatalf("Windows: %v", err)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("windows = %+v, want %+v", got, test.want)
			}
		})
	}
	for _, invalid := range [][2]int64{{0, 0}, {-3, 0}, {8, -1}, {8, 8}, {8, 10}} {
		if _, err := mix.Windows(mixSilence(t, 13), invalid[0], invalid[1]); !errors.Is(err, mix.ErrInvalidRange) {
			t.Errorf("Windows%v = %v, want invalid range", invalid, err)
		}
	}
}

func Test_MIX_037_LateMP3AnalysisSkipsEarlierUndecodableAudio(t *testing.T) {
	data := append(invalidMP3Frame(), bytes.Repeat(silentMP3Frame(false), 110)...)
	source := byteSource("late MP3 with an undecodable first frame", data)
	_, value := open(t, source, mix.OpenOptions{})
	if _, err := mix.Check(source, mix.ReadOptions{}); !errors.Is(err, mix.ErrDecode) {
		t.Fatalf("whole check of fixture = %v, want an early decode error", err)
	}
	selected := mix.FrameInterval{Start: 93*mp3FrameSamples + 7, End: 98*mp3FrameSamples - 3}
	result, err := mix.Analyze(value, &selected, mix.ReadOptions{})
	if err != nil {
		t.Fatalf("Analyze only the late selection: %v", err)
	}
	if result.FrameInterval != selected || !slices.Equal(result.QuietSpans, []mix.FrameInterval{selected}) {
		t.Errorf("late silent MP3 range gave interval %+v and quiet spans %+v, want %+v", result.FrameInterval, result.QuietSpans, selected)
	}
}
