package playback

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
)

// dryShape forwards the source coordinates unchanged for an effect.
type dryShape struct{ input Value }

func (s dryShape) scan(session *readSession, selected frameRange) (int64, error) {
	memory, err := s.input.scan(session, selected)
	return readerOverhead + memory, err
}

func (s dryShape) origins(out []Origin, at int64) []Origin {
	return s.input.appendOrigins(out, at)
}

func (s dryShape) joins(scan *joinScan, selected frameRange) error {
	return s.input.scanJoins(scan, selected)
}

func (s dryShape) strictMixPCM() bool { return s.input.strictMixPCM() }
func (s dryShape) hasJoins() bool     { return s.input.hasJoins() }

type sampleEffect func(int64, stereoSample) stereoSample

type pointShape struct {
	dryShape
	apply sampleEffect
}

func (s pointShape) open(session *readSession, selected frameRange) sampleReader {
	return &pointReader{s.input.openSamples(session, selected), selected.start, s.apply}
}

type pointReader struct {
	input sampleReader
	at    int64
	apply sampleEffect
}

func (p *pointReader) next() (stereoSample, error) {
	frame, err := p.input.next()
	if err != nil {
		return stereoSample{}, err
	}
	frame = p.apply(p.at, frame)
	p.at++
	return frame, nil
}

func scaleSample(sample, multiplier float64) float64 {
	if sample == 0 || multiplier == 0 {
		return 0
	}
	return sample * multiplier
}

func scaleStereo(frame stereoSample, multiplier float64) stereoSample {
	return stereoSample{scaleSample(frame[0], multiplier), scaleSample(frame[1], multiplier)}
}

type decibelGain struct{ db, multiplier float64 }

func newDecibelGain(db float64) decibelGain {
	return decibelGain{db, math.Pow(10, db/20)}
}

func (gain decibelGain) apply(sample float64) float64 {
	if sample != 0 && (math.IsInf(gain.multiplier, 0) || gain.multiplier == 0) {
		level := gain.db + 20*math.Log10(math.Abs(sample))
		return math.Copysign(math.Pow(10, level/20), sample)
	}
	return scaleSample(sample, gain.multiplier)
}

// Gain applies a decibel change to both channels.
func (v Value) Gain(db float64) (Value, error) {
	if !v.valid() {
		return Value{}, invalidValue("value")
	}
	if err := checkNumber("gain", db, -math.MaxFloat64, math.MaxFloat64); err != nil {
		return Value{}, err
	}
	recipe := recipeFor("gain")
	recipe.input(v)
	recipe.number(db)
	gain := newDecibelGain(db)
	return recipe.value(pointShape{dryShape{v}, func(_ int64, sample stereoSample) stereoSample {
		return stereoSample{gain.apply(sample[0]), gain.apply(sample[1])}
	}}, v.frames), nil
}

// Fade applies amplitude-linear fades of the supplied lengths in frames.
func (v Value) Fade(inFrames, outFrames int64) (Value, error) {
	if !v.valid() {
		return Value{}, invalidValue("value")
	}
	if err := checkFades("fade", inFrames, outFrames, v.frames); err != nil {
		return Value{}, err
	}
	recipe := recipeFor("fade")
	recipe.input(v)
	recipe.integer(inFrames)
	recipe.integer(outFrames)
	return recipe.value(pointShape{dryShape{v}, func(at int64, sample stereoSample) stereoSample {
		return scaleStereo(sample, fadeLevel(at, v.frames, inFrames, outFrames))
	}}, v.frames), nil
}

func fadeLevel(at, frames, fadeIn, fadeOut int64) float64 {
	if at < fadeIn {
		return float64(at) / float64(max(1, fadeIn-1))
	}
	if left := frames - 1 - at; left < fadeOut {
		return float64(left) / float64(max(1, fadeOut-1))
	}
	return 1
}

// Width scales the stereo side signal while preserving the middle.
func (v Value) Width(width float64) (Value, error) {
	if !v.valid() {
		return Value{}, invalidValue("value")
	}
	if err := checkNumber("width", width, 0, 2); err != nil {
		return Value{}, err
	}
	recipe := recipeFor("width")
	recipe.input(v)
	recipe.number(width)
	return recipe.value(pointShape{dryShape{v}, func(_ int64, sample stereoSample) stereoSample {
		if width == 1 {
			return sample
		}
		middle := sample[0]*0.5 + sample[1]*0.5
		side := scaleSample(sample[0]*0.5-sample[1]*0.5, width)
		return stereoSample{middle + side, middle - side}
	}}, v.frames), nil
}

// Pan balances both channels starting at start and moving linearly to end if supplied.
func (v Value) Pan(start float64, end *float64) (Value, error) {
	if !v.valid() {
		return Value{}, invalidValue("value")
	}
	pan, err := checkedPan(start, end)
	if err != nil {
		return Value{}, err
	}
	return v.withPan(pan), nil
}

type stereoPan struct{ start, end float64 }

func checkedPan(start float64, end *float64) (stereoPan, error) {
	if err := checkNumber("start pan", start, -1, 1); err != nil {
		return stereoPan{}, err
	}
	finish := start
	if end != nil {
		finish = *end
		if err := checkNumber("end pan", finish, -1, 1); err != nil {
			return stereoPan{}, err
		}
	}
	return stereoPan{start, finish}, nil
}

func (v Value) withPan(pan stereoPan) Value {
	recipe := recipeFor("pan")
	recipe.input(v)
	recipe.number(pan.start)
	recipe.number(pan.end)
	return recipe.value(pointShape{dryShape{v}, func(at int64, sample stereoSample) stereoSample {
		return pan.apply(sample, at, v.frames)
	}}, v.frames)
}

func (p stereoPan) apply(sample stereoSample, at, frames int64) stereoSample {
	if p == (stereoPan{}) {
		return sample
	}
	last := frames - 1
	if at == last && last > 0 {
		return balanceStereo(sample, p.end)
	}
	pan := p.start + (p.end-p.start)*(float64(at)/float64(max(1, last)))
	return balanceStereo(sample, pan)
}

func balanceStereo(sample stereoSample, pan float64) stereoSample {
	return stereoSample{scaleSample(sample[0], 1-max(0, pan)), scaleSample(sample[1], 1+min(0, pan))}
}

// Envelope applies level changes within the supplied intervals.
func (v Value) Envelope(intervals []EnvelopeInterval) (Value, error) {
	if !v.valid() {
		return Value{}, invalidValue("value")
	}
	intervals = slices.Clone(intervals)
	slices.SortStableFunc(intervals, func(a, b EnvelopeInterval) int { return cmp.Compare(a.Start, b.Start) })
	recipe := recipeFor("envelope")
	recipe.input(v)
	var previousEnd int64
	for _, interval := range intervals {
		if err := v.checkRange(interval.Start, interval.End); err != nil {
			return Value{}, err
		}
		if err := checkInteger("envelope start without overlap", interval.Start, previousEnd, v.frames-1); err != nil {
			return Value{}, err
		}
		if err := checkFades("envelope fade", interval.FadeIn, interval.FadeOut, interval.End-interval.Start); err != nil {
			return Value{}, err
		}
		if err := checkNumber("envelope target", interval.Target, 0, math.MaxFloat64); err != nil {
			return Value{}, err
		}
		recipe.integer(interval.Start)
		recipe.integer(interval.End)
		recipe.integer(interval.FadeIn)
		recipe.integer(interval.FadeOut)
		recipe.number(interval.Target)
		previousEnd = interval.End
	}
	return recipe.value(pointShape{dryShape{v}, func(at int64, sample stereoSample) stereoSample {
		index := sort.Search(len(intervals), func(i int) bool { return intervals[i].End > at })
		if index == len(intervals) || at < intervals[index].Start {
			return sample
		}
		interval := intervals[index]
		fade := fadeLevel(at-interval.Start, interval.End-interval.Start, interval.FadeIn, interval.FadeOut)
		return scaleStereo(sample, 1-fade+interval.Target*fade)
	}}, v.frames), nil
}

// Lowpass applies a first-order low-pass filter to both channels.
func (v Value) Lowpass(hz float64) (Value, error) { return v.Filter(nil, &hz) }

// Highpass applies a first-order high-pass filter to both channels.
func (v Value) Highpass(hz float64) (Value, error) { return v.Filter(&hz, nil) }

// Filter applies a high-pass followed by a low-pass. Nil bypasses that stage.
func (v Value) Filter(highpassHz, lowpassHz *float64) (Value, error) {
	if !v.valid() {
		return Value{}, invalidValue("value")
	}
	high, err := checkedCutoff("high-pass cutoff", highpassHz)
	if err != nil {
		return Value{}, err
	}
	low, err := checkedCutoff("low-pass cutoff", lowpassHz)
	if err != nil {
		return Value{}, err
	}
	if high != 0 && low != 0 && high >= low {
		return Value{}, fmt.Errorf("%w: high-pass cutoff %g must be below low-pass cutoff %g", ErrInvalidRange, high, low)
	}
	recipe := recipeFor("filter")
	recipe.input(v)
	recipe.number(high)
	recipe.number(low)
	return recipe.value(filterShape{dryShape{v}, filterBand{newPole(high), newPole(low)}}, v.frames), nil
}

func checkedCutoff(name string, cutoff *float64) (float64, error) {
	if cutoff == nil {
		return 0, nil
	}
	hz := *cutoff
	return hz, checkNumber(name, hz, 20, 20000)
}

type pole struct{ low, high float64 }

func newPole(hz float64) pole {
	if hz == 0 {
		return pole{}
	}
	sin, cos := math.Sincos(hz * (math.Pi / workingRate))
	return pole{sin / (sin + cos), cos / (sin + cos)}
}

func (p pole) apply(sample float64, state *float64, highpass bool) float64 {
	if p.low == 0 {
		return sample
	}
	previous := *state
	*state = (p.high-p.low)*previous + 2*p.low*sample
	if highpass {
		return p.high * (sample - previous)
	}
	return p.low*sample + p.high*previous
}

type filterBand struct{ high, low pole }

func (b filterBand) active() bool { return b.high.low != 0 || b.low.low != 0 }

type bandState struct{ high, low float64 }

func (s *bandState) apply(b filterBand, sample float64) float64 {
	return b.low.apply(b.high.apply(sample, &s.high, true), &s.low, false)
}

// Keep two histories on fixed half-second boundaries. One supplies the output
// while the next warms up from zero. Every read of a frame uses the same
// anchor, and the shortest warm-up is half a second at the slowest cutoff.
const historyFrames = workingRate / 2

func historyStart(at int64) int64 { return max(0, at/historyFrames-1) * historyFrames }

type filterHistory [2]bandState

func (h *filterHistory) apply(b filterBand, at int64, sample float64) float64 {
	block := at / historyFrames
	warming := block % 2
	if at%historyFrames == 0 {
		h[warming] = bandState{}
	}
	newer := h[warming].apply(b, sample)
	if block == 0 {
		return newer
	}
	return h[1-warming].apply(b, sample)
}

type filterShape struct {
	dryShape
	band filterBand
}

func (s filterShape) window(selected frameRange) frameRange {
	if s.band.active() {
		selected.start = historyStart(selected.start)
	}
	return selected
}

func (s filterShape) scan(session *readSession, selected frameRange) (int64, error) {
	return s.dryShape.scan(session, s.window(selected))
}

func (s filterShape) open(session *readSession, selected frameRange) sampleReader {
	window := s.window(selected)
	input := s.input.openSamples(session, window)
	if !s.band.active() {
		return input
	}
	return &filterReader{input: input, at: window.start, first: selected.start, band: s.band, options: session.options}
}

type filterReader struct {
	input     sampleReader
	at, first int64
	band      filterBand
	state     [2]filterHistory
	options   ReadOptions
}

func (r *filterReader) next() (stereoSample, error) {
	for {
		if r.at%256 == 0 {
			if err := r.options.check(); err != nil {
				return stereoSample{}, err
			}
		}
		sample, err := r.input.next()
		if err != nil {
			return stereoSample{}, err
		}
		at := r.at
		r.at++
		for ch := range sample {
			sample[ch] = r.state[ch].apply(r.band, at, sample[ch])
		}
		if at >= r.first {
			return sample, nil
		}
	}
}
