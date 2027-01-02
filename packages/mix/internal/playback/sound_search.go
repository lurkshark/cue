package playback

import (
	"cmp"
	"fmt"
	"math"
	"math/bits"
	"slices"
)

const (
	minSoundScore       = 0.35
	confidentSoundScore = 0.80
)

type SoundMatch struct {
	FrameInterval
	Score     float64
	Uncertain bool
}

func SearchSound(value, sample Value, interval *FrameInterval, options ReadOptions) ([]SoundMatch, error) {
	selected, err := selectInterval(value, interval)
	if err != nil {
		return nil, err
	}
	if !sample.valid() {
		return nil, invalidValue("sample")
	}
	if sample.frames == 0 {
		return nil, fmt.Errorf("%w: sound search requires a nonempty sample", ErrInvalidRange)
	}
	template := frameRange{0, sample.frames}
	fits := template.length() <= selected.End-selected.Start
	session := newReadSession(options)
	var size int
	if fits {
		if err := options.check(); err != nil {
			return nil, err
		}
		// Roots, the template spectrum, the working spectrum, PCM and scores.
		if template.length() >= readMemoryLimit/52 {
			return nil, ErrTooComplex
		}
		size = max(blockFrames, 1<<bits.Len(uint(2*template.length()-1)))
		session.extra = 52*int64(size) + 4*template.length()
	}
	defer session.close()
	if err := session.plan(sample, template); err != nil {
		return nil, err
	}
	if fits {
		if err := session.plan(value, selected.frameRange()); err != nil {
			return nil, err
		}
	}
	if err := session.prepare(1); err != nil {
		return nil, err
	}

	needle := sample.openPreview(session, template)
	if !fits {
		var block [blockFrames]Frame
		var audible bool
		for remaining := sample.frames; remaining > 0; {
			frames := block[:min(remaining, int64(len(block)))]
			if err := needle.readFrames(frames); err != nil {
				return nil, err
			}
			for _, frame := range frames {
				audible = audible || frame != (Frame{})
			}
			remaining -= int64(len(frames))
		}
		if audible {
			return nil, nil
		}
		return nil, silentTemplate()
	}
	search, err := newSoundCorrelator(needle, template.length(), size, session)
	if err != nil {
		return nil, err
	}
	if err := search.scan(value.openPreview(session, selected.frameRange()), selected); err != nil {
		return nil, err
	}
	return search.matches()
}

func silentTemplate() error {
	return fmt.Errorf("%w: sound search requires an audible sample", ErrInvalidRange)
}

type soundPeak struct {
	frame int64
	score float64
}

type soundCorrelator struct {
	length                    int
	roots, template, spectrum []complex128
	energy                    float64
	centered                  bool
	peaks                     []soundPeak
	previous                  soundPeak
	rising                    bool
	session                   *readSession
}

func newSoundCorrelator(input frameReader, length int64, size int, session *readSession) (soundCorrelator, error) {
	pcm := make([]Frame, int(length))
	if err := input.readFrames(pcm); err != nil {
		return soundCorrelator{}, err
	}
	var energy [2]float64
	for _, frame := range pcm {
		for channel, sample := range frame {
			level := float64(sample)
			energy[channel] += level * level
		}
	}
	if max(energy[0], energy[1]) == 0 {
		return soundCorrelator{}, silentTemplate()
	}
	channel := 0
	if energy[1] > energy[0] {
		channel = 1
	}
	search := soundCorrelator{
		length: int(length), roots: fftRoots(size), session: session,
		template: make([]complex128, size), spectrum: make([]complex128, size),
	}
	var sum float64
	for i, frame := range pcm {
		level := float64(frame[channel])
		search.template[search.length-1-i] = complex(level, 0)
		sum += level
	}
	mean := sum / float64(length)
	// A constant sample has no mean-free shape. Its raw correlation
	// supplies candidates, each of which is uncertain regardless of score.
	for _, sample := range search.template[:search.length] {
		centered := real(sample) - mean
		search.energy += centered * centered
	}
	search.centered = search.energy > energy[channel]*1e-12
	if search.centered {
		for i := range search.length {
			search.template[i] -= complex(mean, 0)
		}
	} else {
		search.energy = energy[channel]
	}
	return search, fft(search.template, search.roots, session.options)
}

func (s *soundCorrelator) scan(input frameReader, selected FrameInterval) error {
	pcm := make([]Frame, len(s.spectrum))
	overlap := s.length - 1
	scores := make([]float64, len(pcm)-overlap)
	for at, kept := selected.Start, 0; at < selected.End; kept = overlap {
		count := int(min(int64(len(pcm)-kept), selected.End-at))
		if err := input.readFrames(pcm[kept : kept+count]); err != nil {
			return err
		}
		window := pcm[:kept+count]
		if len(window) >= s.length {
			block := scores[:len(window)-overlap]
			clear(block)
			for channel := range 2 {
				if err := s.scoreBlock(window, channel, block); err != nil {
					return err
				}
			}
			first := at - int64(kept)
			for i, score := range block {
				if err := s.addScore(soundPeak{first + int64(i), score}); err != nil {
					return err
				}
			}
		}
		at += int64(count)
		if at < selected.End {
			copy(pcm[:overlap], pcm[len(pcm)-overlap:])
		}
	}
	// Flush a peak at the last possible start, including a flat maximum.
	return s.addScore(soundPeak{})
}

func (s *soundCorrelator) scoreBlock(pcm []Frame, channel int, scores []float64) error {
	var active bool
	var sum, energy float64
	for i, frame := range pcm {
		value := float64(frame[channel])
		active = active || value != 0
		s.spectrum[i] = complex(value, 0)
		if i < s.length {
			sum += value
			energy += value * value
		}
	}
	if !active {
		return s.session.options.check()
	}
	clear(s.spectrum[len(pcm):])
	if err := fft(s.spectrum, s.roots, s.session.options); err != nil {
		return err
	}
	for i, value := range s.spectrum {
		product := value * s.template[i]
		s.spectrum[i] = complex(real(product), -imag(product))
	}
	if err := fft(s.spectrum, s.roots, s.session.options); err != nil {
		return err
	}
	// The second forward FFT of the conjugate product gives the inverse's
	// real part after scaling. In this overlap the dot products are complete.
	scale := float64(len(s.spectrum))
	for i := range scores {
		windowEnergy := energy
		if s.centered {
			windowEnergy -= sum * sum / float64(s.length)
		}
		if windowEnergy > 0 {
			dot := real(s.spectrum[i+s.length-1]) / scale
			score := math.Abs(dot) / math.Sqrt(s.energy*windowEnergy)
			scores[i] = max(scores[i], min(score, 1))
		}
		if next := i + s.length; next < len(pcm) {
			leaving, entering := float64(pcm[i][channel]), float64(pcm[next][channel])
			sum += entering - leaving
			energy += entering*entering - leaving*leaving
		}
	}
	return s.session.options.check()
}

func (s *soundCorrelator) addScore(next soundPeak) error {
	switch {
	case next.score > s.previous.score:
		s.rising = true
		s.previous = next
	case next.score < s.previous.score:
		if s.rising && s.previous.score >= minSoundScore {
			if len(s.peaks) == cap(s.peaks) {
				// Charge room for growth, the deduplication map and results.
				s.session.extra += int64(max(1, cap(s.peaks))) * 256
				if err := s.session.checkMemory(0); err != nil {
					return err
				}
			}
			s.peaks = append(s.peaks, s.previous)
		}
		s.rising = false
		s.previous = next
	}
	return nil
}

func (s *soundCorrelator) matches() ([]SoundMatch, error) {
	if err := s.session.options.check(); err != nil {
		return nil, err
	}
	slices.SortFunc(s.peaks, func(a, b soundPeak) int {
		if order := cmp.Compare(b.score, a.score); order != 0 {
			return order
		}
		return cmp.Compare(a.frame, b.frame)
	})
	// Inspect neighboring buckets too so a peak near a boundary can be
	// suppressed by a stronger neighbor on the other side of that boundary.
	separation := max(int64(s.length/2), workingRate/1000)
	accepted := make(map[int64]int64)
	var matches []SoundMatch
	for i, peak := range s.peaks {
		if i%256 == 0 {
			if err := s.session.options.check(); err != nil {
				return nil, err
			}
		}
		bucket := peak.frame / separation
		left, haveLeft := accepted[bucket-1]
		right, haveRight := accepted[bucket+1]
		if _, occupied := accepted[bucket]; occupied || haveLeft && peak.frame-left < separation || haveRight && right-peak.frame < separation {
			continue
		}
		accepted[bucket] = peak.frame
		matches = append(matches, SoundMatch{
			FrameInterval: FrameInterval{peak.frame, peak.frame + int64(s.length)},
			Score:         peak.score, Uncertain: !s.centered || peak.score < confidentSoundScore,
		})
	}
	return matches, s.session.options.check()
}
