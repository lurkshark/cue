package media

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strings"
)

const (
	MaxStereoWAVFrames = (math.MaxUint32 - (wavHeader - 8)) / StereoFrameBytes
	mixWindowFrames    = 3500 * StereoRate / 1000
)

type MixCut struct {
	Name        string
	StartMS     int64
	EndMS       int64
	GapBeforeMS int64
	GainDB      float64
	CrossfadeMS int64
}

type MixProblem struct {
	Cut    string
	Reason string
}

func (e *MixProblem) Error() string { return e.Reason }

type MixTimeMap struct {
	Spans []AudioSpan `json:"spans"`
}

type MixLevels struct {
	Peak      float64 `json:"peak"`
	Overloads int64   `json:"overloads"`
}

type MixJoin struct {
	Name       string
	Start, End int64
}

type mixPart struct {
	AudioSpan
	gain            float64
	fadeIn, fadeOut int64
}

// Mix is a validated timeline referencing immutable working PCM. Its contributions
// are summed before metering or encoding, including when rendering only a window.
type Mix struct {
	source   Audio
	parts    []mixPart
	frames   int64
	joins    []MixJoin
	warnings []CutWarning
}

func UncutMix(source Audio, name string) (Mix, error) {
	if source.Frames() > MaxStereoWAVFrames {
		return Mix{}, &MixProblem{Reason: "the working audio exceeds the WAV size limit"}
	}
	mix := Mix{source: source, frames: source.Frames()}
	mix.parts = []mixPart{{
		AudioSpan: AudioSpan{ResultEnd: mix.frames, SourceEnd: mix.frames, SourceDigest: source.source.Digest, Name: name},
		gain:      1,
	}}
	return mix, nil
}

func CompileMix(source Audio, cuts []MixCut, tailMS int64) (Mix, error) {
	mix := Mix{source: source}
	if len(cuts) == 0 {
		return Mix{}, &MixProblem{Reason: "supply at least one cut"}
	}
	seen := make(map[string]bool, len(cuts))
	warned := make(map[int64]bool)
	duration := DurationMS(source.source.Frames, source.source.SampleRate)
	for i, cut := range cuts {
		if strings.TrimSpace(cut.Name) == "" || seen[cut.Name] {
			return Mix{}, &MixProblem{cut.Name, "cut names must be nonblank and unique"}
		}
		seen[cut.Name] = true
		if cut.StartMS < 0 || cut.EndMS < 0 || cut.EndMS > duration {
			return Mix{}, &MixProblem{cut.Name, "cut times must be within the source duration"}
		}
		start := FrameAtMS(cut.StartMS, StereoRate)
		end := source.Frames()
		if cut.EndMS != 0 && cut.EndMS != duration {
			end = FrameAtMS(cut.EndMS, StereoRate)
		}
		if start >= end || end > source.Frames() {
			return Mix{}, &MixProblem{cut.Name, "choose a nonempty half-open cut before EOF"}
		}
		gain := math.Pow(10, cut.GainDB/20)
		// Leave room for two full-scale contributions in PCM sample units.
		if math.IsNaN(gain) || gain > math.MaxFloat64/65536 {
			return Mix{}, &MixProblem{cut.Name, "gain_db is too large to measure"}
		}
		if cut.CrossfadeMS < 0 {
			return Mix{}, &MixProblem{cut.Name, "crossfade_ms must be nonnegative"}
		}
		overlap := FrameAtMS(cut.CrossfadeMS, StereoRate)
		if overlap > end-start || (overlap > 0 &&
			(i == 0 || cut.GapBeforeMS != 0 || overlap > mix.parts[len(mix.parts)-1].length()-mix.parts[len(mix.parts)-1].fadeIn)) {
			return Mix{}, &MixProblem{cut.Name, "crossfade requires adjacent cuts with enough unoverlapped audio and no gap at the join"}
		}
		if err := mix.addGap(cut.GapBeforeMS, cut.Name); err != nil {
			return Mix{}, err
		}
		outputStart := mix.frames - overlap
		if end-start > MaxStereoWAVFrames-outputStart {
			return Mix{}, &MixProblem{cut.Name, "the mix exceeds the WAV size limit"}
		}
		if i > 0 {
			mix.joins = append(mix.joins, MixJoin{cut.Name, outputStart, mix.frames})
		}
		if overlap > 0 {
			mix.parts[len(mix.parts)-1].fadeOut = overlap
		}
		mix.frames = outputStart + end - start
		mix.parts = append(mix.parts, mixPart{
			AudioSpan: AudioSpan{ResultStart: outputStart, ResultEnd: mix.frames, SourceStart: start, SourceEnd: end,
				SourceDigest: source.source.Digest, Name: cut.Name},
			gain: gain, fadeIn: overlap,
		})
	}
	for _, part := range mix.parts {
		if part.SourceDigest == "" {
			continue
		}
		for _, edge := range []struct{ frame, fade int64 }{
			{part.SourceStart, part.fadeIn}, {part.SourceEnd, part.fadeOut},
		} {
			if edge.fade != 0 || warned[edge.frame] {
				continue
			}
			warned[edge.frame] = true
			if warning, ok := source.cutWarning(edge.frame); ok {
				rate := source.source.SampleRate
				warning.CutFrame = outputFrames(warning.CutFrame, StereoRate, rate)
				warning.SuggestedFrame = min(source.source.Frames-1, outputFrames(warning.SuggestedFrame, StereoRate, rate))
				mix.warnings = append(mix.warnings, warning)
			}
		}
	}
	if err := mix.addGap(tailMS, ""); err != nil {
		return Mix{}, err
	}
	return mix, nil
}

func (part mixPart) length() int64 { return part.ResultEnd - part.ResultStart }

func (m *Mix) addGap(ms int64, name string) error {
	if ms < 0 || FrameAtMS(ms, StereoRate) > MaxStereoWAVFrames-m.frames {
		return &MixProblem{name, "silence duration must be nonnegative and fit within the WAV size limit"}
	}
	if ms > 0 {
		end := m.frames + FrameAtMS(ms, StereoRate)
		m.parts = append(m.parts, mixPart{AudioSpan: AudioSpan{ResultStart: m.frames, ResultEnd: end}})
		m.frames = end
	}
	return nil
}

func (m Mix) SourceWAVDigest(check func() error) (string, error) {
	return m.source.WAVDigest(check)
}

func (m Mix) Frames() int64 { return m.frames }

func (m Mix) Warnings() []CutWarning { return m.warnings }

func (m Mix) TimeMap(start, end int64) MixTimeMap {
	spans := []AudioSpan{}
	for _, part := range m.parts {
		span := part.AudioSpan
		first, last := max(start, span.ResultStart), min(end, span.ResultEnd)
		if first >= last {
			continue
		}
		if span.SourceDigest != "" {
			span.SourceStart += first - span.ResultStart
			span.SourceEnd -= span.ResultEnd - last
		}
		span.ResultStart, span.ResultEnd = first, last
		spans = append(spans, span)
	}
	return MixTimeMap{spans}
}

func (m Mix) JoinWindow(name string) (join string, start, end int64, ok bool) {
	for _, join := range m.joins {
		if name == "" || join.Name == name {
			start, end := JoinContextWindow(m.frames, join.Start, join.End)
			return join.Name, start, end, true
		}
	}
	return "", 0, 0, false
}

// Render meters the requested interval and optionally writes it as stereo WAV.
// Fade positions are measured in the full mix even when rendering a window.
func (m Mix) Render(w io.Writer, start, end int64) (MixLevels, error) {
	var levels MixLevels
	if w != nil {
		var header [wavHeader]byte
		writeWAVHeader(header[:], (end-start)*StereoFrameBytes, StereoRate, 2)
		if _, err := w.Write(header[:]); err != nil {
			return levels, err
		}
	}
	const blockFrames = 4096
	var signal [2 * blockFrames]float64
	var pcm [StereoFrameBytes * blockFrames]byte
	first := 0
	for block := start; block < end; block += blockFrames {
		stop := min(block+blockFrames, end)
		samples := signal[:2*(stop-block)]
		clear(samples)
		for first < len(m.parts) && m.parts[first].ResultEnd <= block {
			first++
		}
		for i := first; i < len(m.parts) && m.parts[i].ResultStart < stop; i++ {
			m.parts[i].addSamples(samples, m.source.pcm, block, stop)
		}
		for i, sample := range samples {
			level := math.Abs(sample) / 32768
			levels.Peak = max(levels.Peak, level)
			if level > 1 {
				levels.Overloads++
			}
			if w != nil {
				encoded := int16(min(32767, max(-32768, math.Round(sample))))
				binary.LittleEndian.PutUint16(pcm[2*i:], uint16(encoded))
			}
		}
		if w != nil {
			if _, err := w.Write(pcm[:len(samples)*2]); err != nil {
				return levels, err
			}
		}
	}
	return levels, nil
}

func (part mixPart) addSamples(dst []float64, pcm []byte, start, end int64) {
	if part.SourceDigest == "" {
		return
	}
	for frame := max(start, part.ResultStart); frame < min(end, part.ResultEnd); frame++ {
		local := frame - part.ResultStart
		level := part.gain
		if local < part.fadeIn {
			incoming, _ := overlapWeights(local, part.fadeIn)
			level *= incoming
		} else if fadeFrame := local - (part.length() - part.fadeOut); fadeFrame >= 0 {
			_, outgoing := overlapWeights(fadeFrame, part.fadeOut)
			level *= outgoing
		}
		src := (part.SourceStart + local) * StereoFrameBytes
		index := 2 * (frame - start)
		dst[index] += float64(pcm16(pcm[src:])) * level
		dst[index+1] += float64(pcm16(pcm[src+2:])) * level
	}
}

type PositionedTreatment struct {
	Audio
	StartFrame, ReplaceFrames int64
	Name                      string
	Treatment                 Treatment
	InputGain                 float64 // Zero is the default unity gain.
	DuckDB                    float64
	loop                      audioLoop
}

func (p *PositionedTreatment) SetLoop(frames, overlap int64) error {
	loop, err := newAudioLoop(p.Audio.Frames(), frames, overlap)
	if err != nil {
		return err
	}
	p.loop = loop
	return nil
}

func (p PositionedTreatment) Frames() int64 {
	if p.loop.frames != 0 {
		return p.loop.frames
	}
	return p.Audio.Frames()
}

func (p PositionedTreatment) sourceParts(yield func(int64, Audio) bool) {
	if p.loop.frames == 0 {
		yield(0, p.Audio)
		return
	}
	for start := int64(0); start <= p.loop.lastStart; start += p.loop.stride {
		length := min(p.Audio.Frames(), p.loop.frames-start)
		if !yield(start, p.Audio.selection(0, length)) {
			return
		}
	}
}

// GainEnvelope operates in the finished dry signal's working frame clock.
type GainEnvelope struct {
	Start, End, FadeIn, FadeOut int64
	Target                      float64
}

// MixPlacements accumulates the performance and every treatment at full
// precision. Only the final sum is rounded and checked for PCM16 headroom.
func MixPlacements(base Audio, placements []PositionedTreatment, envelopes []GainEnvelope, reserve func(int64) error, check func() error) (Audio, MixLevels, error) {
	return mixPlacements(base, placements, envelopes, nil, 0, reserve, check)
}

func mixPlacements(base Audio, placements []PositionedTreatment, envelopes []GainEnvelope, speech []SpeechActivitySpan, tailFrames int64, reserve func(int64) error, check func() error) (Audio, MixLevels, error) {
	var levels MixLevels
	var end int64
	start := int64(MaxStereoWAVFrames)
	if err := reserve(int64(len(placements)) * 8); err != nil {
		return Audio{}, levels, err
	}
	extents := make([]int64, len(placements))
	for i, p := range placements {
		extent, err := p.Treatment.Extent(p.Frames())
		if err != nil {
			return Audio{}, levels, err
		}
		if p.StartFrame < 0 || p.StartFrame > MaxStereoWAVFrames-extent {
			return Audio{}, levels, ErrWAVTooLarge
		}
		extents[i] = extent
		start, end = min(start, p.StartFrame), max(end, p.StartFrame+extent)
	}
	start = min(start, end)
	lastSound := max(base.Frames(), end)
	if tailFrames < 0 || tailFrames > MaxStereoWAVFrames-lastSound {
		return Audio{}, levels, ErrWAVTooLarge
	}
	frames := lastSound + tailFrames
	if err := reserve(frames*StereoFrameBytes + (end-start)*16); err != nil {
		return Audio{}, levels, err
	}
	out := Audio{pcm: make([]byte, frames*StereoFrameBytes)}
	copy(out.pcm, base.pcm)
	sum := make([][2]float64, end-start)
	for _, p := range placements {
		if p.ReplaceFrames != 0 {
			if err := check(); err != nil {
				return Audio{}, levels, err
			}
			clear(out.pcm[p.StartFrame*StereoFrameBytes : (p.StartFrame+p.ReplaceFrames)*StereoFrameBytes])
		}
	}
	spans, err := placementMixSpans(base, placements, reserve)
	if err != nil {
		return Audio{}, levels, err
	}
	for i, p := range placements {
		duck := duckingEnvelope{spans: speech}
		if p.DuckDB < 0 {
			duck.target = math.Pow(10, p.DuckDB/20)
		}
		if err := p.treatedFrames(extents[i], reserve, check, func(frame int64, left, right float64, _ bool) error {
			chapterFrame := p.StartFrame + frame
			dst := &sum[chapterFrame-start]
			if p.DuckDB < 0 {
				gain := duck.gainAt(chapterFrame)
				left, right = left*gain, right*gain
			}
			dst[0] += left
			dst[1] += right
			return nil
		}); err != nil {
			return Audio{}, levels, err
		}

	}
	if tailFrames > 0 {
		spans = append(spans, AudioSpan{ResultStart: lastSound, ResultEnd: frames})
	}
	for frame := int64(0); frame < frames; frame++ {
		if frame%4096 == 0 {
			if err := check(); err != nil {
				return Audio{}, levels, err
			}
		}
		gain := envelopeGainAt(frame, &envelopes)
		offset := frame * StereoFrameBytes
		stereo := [2]float64{float64(pcm16(out.pcm[offset:])) * gain, float64(pcm16(out.pcm[offset+2:])) * gain}
		if start <= frame && frame < end {
			stereo[0] += sum[frame-start][0]
			stereo[1] += sum[frame-start][1]
		}
		for channel, sample := range stereo {
			amplitude := math.Abs(sample) / 32768
			if !math.IsNaN(amplitude) {
				levels.Peak = max(levels.Peak, amplitude)
			}
			if amplitude > 1 {
				levels.Overloads++
			}
			if rounded := math.Round(sample); math.IsNaN(rounded) || rounded < -32768 || rounded > 32767 {
				if err := out.markClipped(frame, reserve); err != nil {
					return Audio{}, levels, err
				}
				if math.IsNaN(sample) {
					stereo[channel] = 0
				}
			}
		}
		out.encodeTreatmentFrame(frame, stereo[0], stereo[1])
	}
	digest, err := out.WAVDigest(check)
	return out.WithEditMap("mix", digest, spans, nil), levels, err
}

func placementMixSpans(base Audio, placements []PositionedTreatment, reserve func(int64) error) ([]AudioSpan, error) {
	spans := []AudioSpan{}
	appendSpans := func(source Audio, at int64, name string) error {
		for span := range source.Contributors() {
			if err := reserve(160); err != nil {
				return err
			}
			span.ResultStart += at
			span.ResultEnd += at
			if name != "" {
				span.Name = name
			}
			spans = append(spans, span)
		}
		return nil
	}
	if err := appendSpans(base, 0, ""); err != nil {
		return nil, err
	}
	for _, p := range placements {
		recordParts := func(delay int64) error {
			for offset, source := range p.sourceParts {
				if err := appendSpans(source, p.StartFrame+delay+offset, p.Name); err != nil {
					return err
				}
			}
			return nil
		}
		if err := recordParts(0); err != nil {
			return nil, err
		}
		for _, reflection := range p.Treatment.Acoustics.Reflections {
			if err := recordParts(FrameAtMS(reflection.DelayMS, StereoRate)); err != nil {
				return nil, err
			}
		}
	}
	return spans, nil
}

// ReusePlacementMix carries forward verified PCM for clean ranges. The caller
// groups dirty ranges so every intersecting treatment and envelope fits inside
// its range. Each treatment still starts at its original onset.
func ReusePlacementMix(base Audio, placements []PositionedTreatment, envelopes []GainEnvelope, out Audio,
	dirty []AudioTimeMap, reserve func(int64) error, check func() error) (Audio, error) {
	for _, span := range dirty {
		start, end := span.StartFrame, span.EndFrame
		var dry Audio
		if start < base.Frames() {
			dry = base.selection(start, min(end, base.Frames()))
		}
		var local []PositionedTreatment
		lastSound := dry.Frames()
		for _, p := range placements {
			extent, err := p.Treatment.Extent(p.Frames())
			if err != nil {
				return Audio{}, err
			}
			if p.StartFrame < end && p.StartFrame+extent > start {
				p.StartFrame -= start
				lastSound = max(lastSound, p.StartFrame+extent)
				local = append(local, p)
			}
		}
		var gains []GainEnvelope
		for _, e := range envelopes {
			if e.Start < end && start < e.End {
				e.Start -= start
				e.End -= start
				gains = append(gains, e)
			}
		}
		region, _, err := mixPlacements(dry, local, gains, nil, end-start-lastSound, reserve, check)
		if err != nil {
			return Audio{}, err
		}
		if region.HasClipping() {
			return Audio{}, ErrPlacementRangeOverload
		}
		copy(out.pcm[start*StereoFrameBytes:end*StereoFrameBytes], region.pcm)
	}
	spans, err := placementMixSpans(base, placements, reserve)
	if err != nil {
		return Audio{}, err
	}
	digest, err := out.WAVDigest(check)
	return out.WithEditMap("mix", digest, spans, nil), err
}

var ErrPlacementRangeOverload = errors.New("placement range exceeds PCM16 headroom")

func envelopeGainAt(frame int64, envelopes *[]GainEnvelope) float64 {
	for len(*envelopes) != 0 && frame >= (*envelopes)[0].End {
		*envelopes = (*envelopes)[1:]
	}
	if len(*envelopes) == 0 || frame < (*envelopes)[0].Start {
		return 1
	}
	e := (*envelopes)[0]
	fade := fadeLevel(frame-e.Start, e.End-e.Start, e.FadeIn, e.FadeOut)
	return 1 - fade + e.Target*fade
}
