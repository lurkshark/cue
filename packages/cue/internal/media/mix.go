package media

import (
	"encoding/binary"
	"errors"
	"io"
	"iter"
	"math"
	"strings"
	"unsafe"
)

const (
	MaxStereoWAVFrames = (math.MaxUint32 - (wavHeader - 8)) / StereoFrameBytes
	mixWindowFrames    = 3500 * StereoRate / 1000
	mixBlockFrames     = 4096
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
	var signal [2 * mixBlockFrames]float64
	var pcm [StereoFrameBytes * mixBlockFrames]byte
	first := 0
	for block := start; block < end; block += mixBlockFrames {
		stop := min(block+mixBlockFrames, end)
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
	return mixPlacements(mixBase{audio: base, frames: base.Frames()}, placements, envelopes, nil, 0, reserve, check)
}

// A mapped base reads dialogue directly from its original PCM. Its gaps need
// only timeline spans, even when they cover minutes of the chapter.
type mixBase struct {
	audio  Audio
	frames int64
	spans  []AudioSpan
}

func (b mixBase) contributors() iter.Seq[AudioSpan] {
	if b.spans == nil {
		return b.audio.Contributors()
	}
	return func(yield func(AudioSpan) bool) {
		for _, span := range b.spans {
			if !yield(span) {
				return
			}
		}
	}
}

// copyBlock visits dry spans in chronological order and fills gaps with zero.
func (b *mixBase) copyBlock(dst []byte, start, end int64) {
	clear(dst)
	if b.spans == nil {
		if start < b.frames {
			copy(dst, b.audio.pcm[start*StereoFrameBytes:min(end, b.frames)*StereoFrameBytes])
		}
		return
	}
	for len(b.spans) > 0 && b.spans[0].ResultEnd <= start {
		b.spans = b.spans[1:]
	}
	for _, span := range b.spans {
		if span.ResultStart >= end {
			break
		}
		if span.SourceDigest != "" {
			first, last := max(start, span.ResultStart), min(end, span.ResultEnd)
			source := span.SourceStart + first - span.ResultStart
			copy(dst[(first-start)*StereoFrameBytes:], b.audio.pcm[source*StereoFrameBytes:(source+last-first)*StereoFrameBytes])
		}
	}
}

type placementReader struct {
	extent int64
	audio  *treatmentReader
	duck   duckingEnvelope
}

type placementMixer struct {
	base       mixBase
	placements []PositionedTreatment
	readers    []placementReader
	envelopes  []GainEnvelope
	speech     []SpeechActivitySpan
	lastSound  int64
	reserve    func(int64) error
}

const placementReaderBytes = int64(unsafe.Sizeof(placementReader{}))

func newPlacementMixer(base mixBase, placements []PositionedTreatment, envelopes []GainEnvelope, speech []SpeechActivitySpan, reserve func(int64) error) (placementMixer, error) {
	bytes := int64(len(placements)) * placementReaderBytes
	if err := reserve(bytes); err != nil {
		return placementMixer{}, err
	}
	m := placementMixer{
		base: base, placements: placements, readers: make([]placementReader, len(placements)),
		envelopes: envelopes, speech: speech, lastSound: base.frames, reserve: reserve,
	}
	for i, p := range placements {
		extent, err := p.Treatment.Extent(p.Frames())
		if err != nil || p.StartFrame < 0 || p.StartFrame > MaxStereoWAVFrames-extent {
			m.release()
			if err != nil {
				return placementMixer{}, err
			}
			return placementMixer{}, ErrWAVTooLarge
		}
		m.readers[i].extent = extent
		m.lastSound = max(m.lastSound, p.StartFrame+extent)
	}
	return m, nil
}

// Filter state and delay lines exist only while their placement is active.
func (m *placementMixer) release() {
	for i := range m.readers {
		m.readers[i].release(m.reserve)
	}
	if len(m.readers) != 0 {
		_ = m.reserve(-int64(len(m.readers)) * placementReaderBytes)
		m.readers = nil
	}
}

const treatmentReaderBytes = int64(unsafe.Sizeof(treatmentReader{}))

func (r *placementReader) release(reserve func(int64) error) {
	if r.audio != nil {
		r.audio.release(reserve)
		r.audio = nil
		_ = reserve(-treatmentReaderBytes)
	}
}

func (m *placementMixer) block(pcm []byte, sum [][2]float64, start, end int64, measure func(int64, float64) error) error {
	m.base.copyBlock(pcm, start, end)
	clear(sum)
	// Visit in placement order to preserve the exact floating-point sum.
	for i, p := range m.placements {
		r := &m.readers[i]
		first, last := max(start, p.StartFrame), min(end, p.StartFrame+r.extent)
		if first >= last {
			continue
		}
		if r.audio == nil {
			if err := m.reserve(treatmentReaderBytes); err != nil {
				return err
			}
			r.audio = new(treatmentReader)
			if err := r.audio.start(p, r.extent, m.reserve); err != nil {
				return err
			}
			if p.DuckDB < 0 {
				r.duck = duckingEnvelope{spans: m.speech, target: math.Pow(10, p.DuckDB/20)}
			}
		}
		if stop := min(end, p.StartFrame+p.ReplaceFrames); stop > first {
			clear(pcm[(first-start)*StereoFrameBytes : (stop-start)*StereoFrameBytes])
		}
		for frame := first; frame < last; frame++ {
			left, right, _ := r.audio.next()
			if p.DuckDB < 0 {
				gain := r.duck.gainAt(frame)
				left, right = left*gain, right*gain
			}
			dst := &sum[frame-start]
			dst[0] += left
			dst[1] += right
		}
		if last == p.StartFrame+r.extent {
			r.release(m.reserve)
		}
	}
	for i, placed := range sum {
		frame := start + int64(i)
		gain := envelopeGainAt(frame, &m.envelopes)
		offset := i * StereoFrameBytes
		left := float64(pcm16(pcm[offset:]))*gain + placed[0]
		right := float64(pcm16(pcm[offset+2:]))*gain + placed[1]
		for channel, sample := range [2]float64{left, right} {
			if err := measure(frame, sample); err != nil {
				return err
			}
			if math.IsNaN(sample) {
				sample = 0
			}
			binary.LittleEndian.PutUint16(pcm[offset+2*channel:], treatmentPCM(sample))
		}
	}
	return nil
}

func clipsMixSample(sample float64) bool {
	rounded := math.Round(sample)
	return math.IsNaN(rounded) || rounded < -32768 || rounded > 32767
}

func mixPlacements(base mixBase, placements []PositionedTreatment, envelopes []GainEnvelope, speech []SpeechActivitySpan, tailFrames int64, reserve func(int64) error, check func() error) (Audio, MixLevels, error) {
	var levels MixLevels
	m, err := newPlacementMixer(base, placements, envelopes, speech, reserve)
	if err != nil {
		return Audio{}, levels, err
	}
	defer m.release()
	if tailFrames < 0 || tailFrames > MaxStereoWAVFrames-m.lastSound {
		return Audio{}, levels, ErrWAVTooLarge
	}
	frames := m.lastSound + tailFrames
	spans, err := placementMixSpans(base.contributors(), placements, reserve)
	if err != nil {
		return Audio{}, levels, err
	}
	if tailFrames > 0 {
		spans = append(spans, AudioSpan{ResultStart: m.lastSound, ResultEnd: frames})
	}
	if err := reserve(frames * StereoFrameBytes); err != nil {
		return Audio{}, levels, err
	}
	out := Audio{pcm: make([]byte, frames*StereoFrameBytes)}
	measure := func(frame int64, sample float64) error {
		amplitude := math.Abs(sample) / 32768
		if !math.IsNaN(amplitude) {
			levels.Peak = max(levels.Peak, amplitude)
		}
		if amplitude > 1 {
			levels.Overloads++
		}
		if clipsMixSample(sample) {
			return out.markClipped(frame, reserve)
		}
		return nil
	}
	if err := m.render(out.pcm, measure, check); err != nil {
		return Audio{}, levels, err
	}
	digest, err := out.WAVDigest(check)
	return out.WithEditMap("mix", digest, spans, nil), levels, err
}

func (m *placementMixer) render(pcm []byte, measure func(int64, float64) error, check func() error) error {
	const sumBytes = mixBlockFrames * 16
	if err := m.reserve(sumBytes); err != nil {
		return err
	}
	defer func() { _ = m.reserve(-sumBytes) }()
	var sum [mixBlockFrames][2]float64
	frames := int64(len(pcm)) / StereoFrameBytes
	for start := int64(0); start < frames; start += mixBlockFrames {
		if err := check(); err != nil {
			return err
		}
		end := min(frames, start+mixBlockFrames)
		if err := m.block(pcm[start*StereoFrameBytes:end*StereoFrameBytes], sum[:end-start], start, end, measure); err != nil {
			return err
		}
	}
	return nil
}

func placementMixSpans(base iter.Seq[AudioSpan], placements []PositionedTreatment, reserve func(int64) error) ([]AudioSpan, error) {
	spans := []AudioSpan{}
	err := appendPlacementMixSpans(&spans, base, placements, reserve)
	return spans, err
}

func appendPlacementMixSpans(spans *[]AudioSpan, base iter.Seq[AudioSpan], placements []PositionedTreatment, reserve func(int64) error) error {
	appendSpans := func(source iter.Seq[AudioSpan], at int64, name string) error {
		for span := range source {
			if err := reserve(160); err != nil {
				return err
			}
			span.ResultStart += at
			span.ResultEnd += at
			if name != "" {
				span.Name = name
			}
			*spans = append(*spans, span)
		}
		return nil
	}
	if err := appendSpans(base, 0, ""); err != nil {
		return err
	}
	for _, p := range placements {
		recordParts := func(delay int64) error {
			for offset, source := range p.sourceParts {
				if err := appendSpans(source.Contributors(), p.StartFrame+delay+offset, p.Name); err != nil {
					return err
				}
			}
			return nil
		}
		if err := recordParts(0); err != nil {
			return err
		}
		for _, reflection := range p.Treatment.Acoustics.Reflections {
			if err := recordParts(FrameAtMS(reflection.DelayMS, StereoRate)); err != nil {
				return err
			}
		}
	}
	return nil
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
		for _, p := range placements {
			extent, err := p.Treatment.Extent(p.Frames())
			if err != nil {
				return Audio{}, err
			}
			if p.StartFrame < end && p.StartFrame+extent > start {
				p.StartFrame -= start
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
		m, err := newPlacementMixer(mixBase{audio: dry, frames: dry.Frames()}, local, gains, nil, reserve)
		if err != nil {
			return Audio{}, err
		}
		if m.lastSound > end-start {
			m.release()
			return Audio{}, ErrWAVTooLarge
		}
		err = m.render(out.pcm[start*StereoFrameBytes:end*StereoFrameBytes], func(_ int64, sample float64) error {
			if clipsMixSample(sample) {
				return ErrPlacementRangeOverload
			}
			return nil
		}, check)
		m.release()
		if err != nil {
			return Audio{}, err
		}
	}
	spans, err := placementMixSpans(base.Contributors(), placements, reserve)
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
