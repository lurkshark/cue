package playback

import (
	"cmp"
	"math"
	"slices"
)

const maxReflections = 12

type returnSettings struct {
	delay int64
	gain  decibelGain
	pan   float64
	band  filterBand
}

type reflectionShape struct {
	dryShape
	returns []returnSettings
	tail    int64
	pan     stereoPan
}

// Reflections adds the supplied delayed returns and retains the final tail.
func (v Value) Reflections(reflections []Reflection) (Value, error) {
	if !v.valid() {
		return Value{}, invalidValue("value")
	}
	return v.room(reflections, stereoPan{})
}

func (v Value) room(reflections []Reflection, pan stereoPan) (Value, error) {
	if err := checkInteger("reflection count", int64(len(reflections)), 0, maxReflections); err != nil {
		return Value{}, err
	}
	recipe := recipeFor("reflections")
	recipe.input(v)
	shape := &reflectionShape{dryShape: dryShape{v}, returns: make([]returnSettings, 0, len(reflections)), pan: pan}
	for _, reflection := range reflections {
		if err := checkInteger("reflection delay in ms", reflection.DelayMS, 1, 500); err != nil {
			return Value{}, err
		}
		if err := checkNumber("reflection gain", reflection.GainDB, -math.MaxFloat64, math.MaxFloat64); err != nil {
			return Value{}, err
		}
		if err := checkNumber("reflection pan", reflection.Pan, -1, 1); err != nil {
			return Value{}, err
		}
		hz, err := checkedCutoff("reflection low-pass cutoff", reflection.LowpassHz)
		if err != nil {
			return Value{}, err
		}
		delay := reflection.DelayMS * (workingRate / 1000)
		shape.returns = append(shape.returns, returnSettings{
			delay: delay, gain: newDecibelGain(reflection.GainDB), pan: reflection.Pan,
			band: filterBand{low: newPole(hz)},
		})
		shape.tail = max(shape.tail, delay)
		recipe.integer(delay)
		recipe.number(reflection.GainDB)
		recipe.number(reflection.Pan)
		recipe.number(hz)
	}
	if pan != (stereoPan{}) {
		recipe.number(pan.start)
		recipe.number(pan.end)
	}
	if v.frames == 0 {
		shape.tail = 0
	}
	if err := checkInteger("reflection tail in frames", shape.tail, 0, math.MaxInt64-v.frames); err != nil {
		return Value{}, err
	}
	return recipe.value(shape, v.frames+shape.tail), nil
}

func (s *reflectionShape) origins(out []Origin, at int64) []Origin {
	if at < s.input.frames {
		out = s.input.appendOrigins(out, at)
	}
	for _, reflection := range s.returns {
		if input := at - reflection.delay; input >= 0 && input < s.input.frames {
			out = s.input.appendOrigins(out, input)
		}
	}
	return out
}

type returnWindow struct {
	settings returnSettings
	input    frameRange
}

func (s *reflectionShape) windows(selected frameRange) ([]returnWindow, []frameRange) {
	taps := make([]returnWindow, 0, len(s.returns))
	inputs := make([]frameRange, 0, 1+len(s.returns))
	if direct := (frameRange{selected.start, min(s.input.frames, selected.end)}); direct.start < direct.end {
		inputs = append(inputs, direct)
	}
	for _, settings := range s.returns {
		input := frameRange{max(0, selected.start-settings.delay), min(s.input.frames, selected.end-settings.delay)}
		if input.start >= input.end {
			continue
		}
		if settings.band.active() {
			input.start = historyStart(input.start)
		}
		taps = append(taps, returnWindow{settings, input})
		inputs = append(inputs, input)
	}
	// Adjacent returns can share decoded dry samples. Merge their input
	// intervals and skip any dry frames that reach no requested output.
	slices.SortFunc(inputs, func(a, b frameRange) int { return cmp.Compare(a.start, b.start) })
	merged := inputs[:0]
	for _, input := range inputs {
		if n := len(merged); n != 0 && input.start <= merged[n-1].end {
			merged[n-1].end = max(merged[n-1].end, input.end)
		} else {
			merged = append(merged, input)
		}
	}
	return taps, merged
}

func (s *reflectionShape) scan(session *readSession, selected frameRange) (int64, error) {
	_, inputs := s.windows(selected)
	var peak int64
	for _, input := range inputs {
		memory, err := s.input.scan(session, input)
		if err != nil {
			return 0, err
		}
		peak = max(peak, memory)
	}
	queue := 16 * (min(s.tail, selected.length()-1) + 1)
	return peak + queue + 8*readerOverhead, nil
}

func (s *reflectionShape) open(session *readSession, selected frameRange) sampleReader {
	if s.tail == 0 {
		return s.input.openSamples(session, selected)
	}
	taps, inputs := s.windows(selected)
	return &reflectionReader{
		source: s.input, session: session, taps: taps, inputs: inputs,
		queue:    make([]stereoSample, min(s.tail, selected.length()-1)+1),
		selected: selected, at: selected.start, pan: s.pan,
	}
}

type reflectionReader struct {
	source   Value
	session  *readSession
	taps     []returnWindow
	states   [maxReflections]filterHistory
	inputs   []frameRange
	dry      sampleReader
	inputAt  int64
	queue    []stereoSample
	selected frameRange
	at       int64
	pan      stereoPan
}

func (r *reflectionReader) next() (stereoSample, error) {
	at := r.at
	r.at++
	for len(r.inputs) > 0 && r.inputs[0].start <= at {
		window := r.inputs[0]
		if r.dry == nil {
			r.dry = r.source.openSamples(r.session, window)
			r.inputAt = window.start
		}
		for r.inputAt <= at && r.inputAt < window.end {
			if r.inputAt%256 == 0 {
				if err := r.session.options.check(); err != nil {
					return stereoSample{}, err
				}
			}
			frame, err := r.dry.next()
			if err != nil {
				return stereoSample{}, err
			}
			r.feed(r.inputAt, frame)
			r.inputAt++
		}
		if r.inputAt < window.end {
			break
		}
		r.inputs = r.inputs[1:]
		r.dry = nil
	}
	index := at % int64(len(r.queue))
	result := r.queue[index]
	r.queue[index] = stereoSample{}
	return result, nil
}

func (r *reflectionReader) feed(at int64, direct stereoSample) {
	middle := direct[0]*0.5 + direct[1]*0.5
	for i, tap := range r.taps {
		if at < tap.input.start || at >= tap.input.end {
			continue
		}
		sample := middle
		if tap.settings.band.active() {
			sample = r.states[i].apply(tap.settings.band, at, sample)
		}
		output := at + tap.settings.delay
		if output >= r.selected.start && output < r.selected.end {
			scaled := tap.settings.gain.apply(sample)
			r.add(output, balanceStereo(stereoSample{scaled, scaled}, tap.settings.pan))
		}
	}
	if at >= r.selected.start {
		r.add(at, r.pan.apply(direct, at, r.source.frames))
	}
}

func (r *reflectionReader) add(at int64, sample stereoSample) {
	dst := &r.queue[at%int64(len(r.queue))]
	for ch := range sample {
		dst[ch] += sample[ch]
	}
}
