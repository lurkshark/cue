package evals_test

import (
	"math"
	"slices"
	"testing"
)

func Test_CUE_121_AmbienceRepeatsWithEqualPowerThroughExactEnd(t *testing.T) {
	m := layeredFrame
	dialogue := make([]int16, 2*(m(150)+7))
	copy(dialogue, layeredDialoguePCM())
	f := newLayeredFixture(t, dialogue, layeredSoundCue("room", "ambience"))
	// The retained selection is exactly three overlaps long after trimming.
	// Different heads and tails in each channel make join weights observable.
	clip := make([]int16, 2*m(12))
	for i := range m(12) {
		clip[2*i], clip[2*i+1] = int16(1000+3*i), int16(-2900+2*i)
	}
	raw := append(slices.Repeat([]int16{19000, -20000}, m(2)), clip...)
	raw = append(raw, slices.Repeat([]int16{21000, -22000}, m(3))...)
	bed := f.importTake(t, "room", "room-recording", raw)
	layer := layeredLayer{
		AudioSHA256: bed.Digest, Anchor: "start", OffsetMS: 13,
		TrimStartMS: 2, TrimEndMS: 3, CrossfadeMS: 4, Until: &layeredEnd{Anchor: "finish"},
	}

	t.Run("fractional dialogue finish", func(t *testing.T) {
		draft := f.draft()
		draft.Layers["room"] = layer
		draft.TailMS = 9
		path := writeLayeredDraft(t, draft)
		report := f.check(t, path)
		finish := len(dialogue) / 2
		assertLayeredLayer(t, report, "room", bed, m(2), m(14), m(13), finish, finish)

		want := make([]int16, 2*(finish+m(9)))
		copy(want, dialogue)
		const repeats = 17 // 12 ms source, 8 ms between starts, 137 ms and seven frames to fill.
		for frame := range finish - m(13) {
			repeat := min(frame/m(8), repeats-1)
			pos := frame - repeat*m(8)
			for ch := range 2 {
				sample := float64(clip[2*pos+ch])
				if repeat > 0 && pos < m(4) {
					theta := math.Pi / 2 * float64(pos) / float64(m(4)-1)
					outgoing := float64(clip[2*(pos+m(8))+ch])
					sample = outgoing*math.Cos(theta) + sample*math.Sin(theta)
				}
				want[2*(m(13)+frame)+ch] += int16(math.Round(sample))
			}
		}
		assertLayeredPCM(t, f.render(t, path, report), want, 2)
	})

	t.Run("named gap without overlap", func(t *testing.T) {
		layer := layer
		draft := f.draft()
		draft.LeadInMS = 6
		draft.Gaps = []layeredGap{{Name: "rest", AtMS: 58, DurationMS: 11}}
		layer.Until, layer.CrossfadeMS = &layeredEnd{Gap: "rest"}, 0
		draft.Layers["room"] = layer
		path := writeLayeredDraft(t, draft)
		report := f.check(t, path)
		assertLayeredGap(t, report, 0, "rest", m(58), m(64), m(75))
		assertLayeredLayer(t, report, "room", bed, m(2), m(14), m(13), m(64), m(64))

		want := make([]int16, len(dialogue)+2*m(17))
		copy(want[2*m(6):], dialogue[:2*m(58)])
		copy(want[2*m(75):], dialogue[2*m(58):])
		for start := m(13); start < m(64); start += m(12) {
			frames := min(m(12), m(64)-start)
			addLayeredPCM(want, clip[:2*frames], start)
		}
		assertEditPCM(t, f.render(t, path, report), want)
	})
}

func Test_CUE_121_InvalidAmbienceLoopsIdentifyLayer(t *testing.T) {
	f := newLayeredFixture(t, layeredDialoguePCM(), layeredSoundCue("room", "ambience"))
	bed := f.importTake(t, "room", "room-recording", slices.Repeat([]int16{1200, -1800}, layeredFrame(17)))
	for _, tc := range []struct {
		name                   string
		start, trim, crossfade int
		until                  layeredEnd
	}{
		{name: "no frames after trim", trim: 17, until: layeredEnd{Anchor: "finish"}},
		{name: "end at start", until: layeredEnd{Anchor: "start"}},
		{name: "end before start", start: 1, until: layeredEnd{Anchor: "start"}},
		{name: "negative fade", crossfade: -1, until: layeredEnd{Anchor: "finish"}},
		{name: "trim leaves less than three fade lengths", trim: 3, crossfade: 5, until: layeredEnd{Anchor: "finish"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := f.draft()
			draft.Layers["room"] = layeredLayer{
				AudioSHA256: bed.Digest, Anchor: "start", OffsetMS: tc.start,
				TrimEndMS: tc.trim, CrossfadeMS: tc.crossfade, Until: &tc.until,
			}
			f.reject(t, draft, "INVALID_MIX_DRAFT", "room")
		})
	}
}

func Test_CUE_122_DuckingFollowsDetectedDialogueAndChangesOnlyOneLayer(t *testing.T) {
	m := layeredFrame
	dialogue := make([]int16, 2*m(1800))
	for _, bounds := range [][2]int{{405, 475}, {965, 1035}, {1425, 1495}} {
		for frame := m(bounds[0]); frame < m(bounds[1]); frame++ {
			// A square wave at 375 Hz gives a clear signal in each active window.
			sign := int16(1 - 2*(frame/64%2))
			dialogue[2*frame], dialogue[2*frame+1] = 8000*sign, 4800*sign
		}
	}
	f := newLayeredFixture(t, dialogue, layeredSoundCue("room", "ambience"), layeredSoundCue("score", "music"))
	// Both layers exceed the dry timeline. Their audio must never drive detection.
	roomPCM := slices.Repeat([]int16{6000, -3600}, m(2300))
	scorePCM := slices.Repeat([]int16{-1400, 1100}, m(2300))
	room := f.importTake(t, "room", "room-recording", roomPCM)
	score := f.importTake(t, "score", "score-recording", scorePCM)
	render := func(t *testing.T, duckDB *float64) ([]int16, layeredReport) {
		t.Helper()
		draft := f.draft()
		draft.LeadInMS, draft.TailMS = 40, 100
		draft.Gaps = []layeredGap{{Name: "interval", AtMS: 1100, DurationMS: 120}}
		draft.Layers["room"] = layeredLayer{AudioSHA256: room.Digest, Anchor: "start", DuckDB: duckDB}
		draft.Layers["score"] = layeredLayer{AudioSHA256: score.Digest, Anchor: "start"}
		path := writeLayeredDraft(t, draft)
		checked := f.check(t, path)
		return f.render(t, path, checked), checked
	}
	baseline, _ := render(t, nil)
	want := make([]int16, 2*m(2400))
	copy(want[2*m(40):], dialogue[:2*m(1100)])
	copy(want[2*m(1260):], dialogue[2*m(1100):])
	addLayeredPCM(want, roomPCM, 0)
	addLayeredPCM(want, scorePCM, 0)
	assertEditPCM(t, baseline, want)

	t.Run("zero dB preserves levels", func(t *testing.T) {
		zero := 0.0
		pcm, _ := render(t, &zero)
		assertEditPCM(t, pcm, baseline)
	})

	t.Run("active spans and envelope", func(t *testing.T) {
		halfGain := 20 * math.Log10(0.5)
		pcm, checked := render(t, &halfGain)
		assertLayeredLayer(t, checked, "room", room, 0, m(2300), 0, m(2300), m(2300))
		assertLayeredLayer(t, checked, "score", score, 0, m(2300), 0, m(2300), m(2300))
		// The first break is 480 ms after windowing. The fixed gap makes the
		// second break exactly 500 ms on the chapter clock.
		spans := []layeredActivitySpan{{m(440), m(1080)}, {m(1580), m(1660)}}
		if !slices.Equal(checked.ActiveSpeechSpans, spans) {
			t.Errorf("detected speech spans = %+v, want %+v", checked.ActiveSpeechSpans, spans)
		}
		if len(pcm) != len(baseline) {
			t.Fatalf("ducked mix has %d frames, want %d", len(pcm)/2, len(baseline)/2)
		}
		assertEditPCM(t, pcm[:2*m(320)], baseline[:2*m(320)])
		assertEditPCM(t, pcm[2*m(2060):], baseline[2*m(2060):])
		for _, span := range spans {
			for frame := span.StartFrame; frame < span.EndFrame; frame++ {
				assertTreatmentFrame(t, pcm, frame, int(baseline[2*frame])-3000, int(baseline[2*frame+1])+1800, 2)
			}
		}

		attenuation := func(ms int) int {
			frame := m(ms)
			left := int(baseline[2*frame]) - int(pcm[2*frame])
			right := int(pcm[2*frame+1]) - int(baseline[2*frame+1])
			if math.Abs(float64(right)-0.6*float64(left)) > 2 {
				t.Errorf("at %d ms attenuation changes the stereo balance: left %d, right %d", ms, left, right)
			}
			return left
		}
		early, late := attenuation(330), attenuation(420)
		if early <= 0 || late <= early || late >= 3000 {
			t.Errorf("anticipatory attenuation at 330 and 420 ms = %d, %d, want increasing values between 0 and 3000", early, late)
		}
		recovering, quiet, returning := attenuation(1280), attenuation(1420), attenuation(1540)
		if quiet < 0 || recovering <= quiet || returning <= quiet || recovering >= 3000 || returning >= 3000 {
			t.Errorf("attenuation at 1280, 1420, and 1540 ms = %d, %d, %d, want recovery followed by another anticipatory ramp", recovering, quiet, returning)
		}
		early, late = attenuation(1700), attenuation(2040)
		if late <= 0 || early <= late || early >= 3000 {
			t.Errorf("recovery attenuation at 1700 and 2040 ms = %d, %d, want decreasing values between 0 and 3000", early, late)
		}
	})
}
