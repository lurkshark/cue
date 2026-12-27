package media

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"io"
	"math"
	"math/bits"
	"slices"
)

const (
	minSoundScore       = 0.35
	confidentSoundScore = 0.80
)

type SoundMatch struct {
	AnalysisSpan
	StartFrame, EndFrame int64
	Score                float64
	Uncertain            bool
}

type SoundSearch struct {
	audioInfo
	Matches []SoundMatch
}

type SoundSample struct {
	window  Window
	channel int
}

func ReadSoundSample(path string) (SoundSample, error) {
	window, err := ReadWholeTake(path)
	if err != nil {
		return SoundSample{}, err
	}
	return soundSample(window, func() error { return nil })
}

func soundSample(window Window, check func() error) (SoundSample, error) {
	var energy [2]float64
	for frame := range window.Frames {
		if frame%8192 == 0 {
			if err := check(); err != nil {
				return SoundSample{}, err
			}
		}
		for channel := range window.Channels {
			value := float64(window.sample(frame, channel))
			energy[channel] += value * value
		}
	}
	if max(energy[0], energy[1]) == 0 {
		return SoundSample{}, ErrSilentAudio
	}
	sample := SoundSample{window: window}
	if energy[1] > energy[0] {
		sample.channel = 1
	}
	return sample, nil
}

func (s SoundSample) Search(source io.Reader, label string) (SoundSearch, error) {
	var matches []SoundMatch
	info, _, err := readAudio(source, label, func(input io.Reader, rate int64, channels, pcmChannels int) (int64, error) {
		search, err := newSoundCorrelator(s, rate, nil)
		if err != nil {
			return 0, err
		}
		frames, err := search.scan(input, channels, pcmChannels)
		matches = search.matches(rate, nil)
		return frames, err
	})
	return SoundSearch{audioInfo: info, Matches: matches}, err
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
	reserve                   func(int64) error
}

func newSoundCorrelator(sample SoundSample, rate int64, check func() error) (soundCorrelator, error) {
	length := sample.window.OutputFrames(sample.window.Frames, int(rate))
	size := max(8192, 1<<bits.Len(uint(2*length-1)))
	search := soundCorrelator{
		length: length, roots: fftRoots(size),
		template: make([]complex128, size), spectrum: make([]complex128, size),
	}
	var sum, rawEnergy float64
	for start := 0; start < length; start += resampleBlockFrames {
		if check != nil {
			if err := check(); err != nil {
				return soundCorrelator{}, err
			}
		}
		end := min(start+resampleBlockFrames, length)
		converted, err := sample.window.resample(sample.window.Frames, int64(start), int64(end), rate, sample.channel, "")
		if err != nil {
			return soundCorrelator{}, err
		}
		for i, value := range converted {
			search.template[length-1-start-i] = complex(value, 0)
			sum += value
			rawEnergy += value * value
		}
	}
	mean := sum / float64(length)
	// A constant sample has no mean-free shape. A raw correlation can still
	// suggest where to listen, with uncertainty regardless of its score.
	for _, value := range search.template[:length] {
		centered := real(value) - mean
		search.energy += centered * centered
	}
	search.centered = search.energy > rawEnergy*1e-12
	if search.centered {
		for i := range length {
			search.template[i] -= complex(mean, 0)
		}
	} else {
		search.energy = rawEnergy
	}
	fft(search.template, search.roots)
	return search, nil
}

func (s *soundCorrelator) scan(input io.Reader, channels, pcmChannels int) (int64, error) {
	frameBytes := pcmChannels * 2
	pcm := make([]byte, len(s.spectrum)*frameBytes)
	overlap := (s.length - 1) * frameBytes
	scores := make([]float64, len(s.spectrum)-s.length+1)
	var frames int64
	for kept := 0; ; kept = overlap {
		read, err := io.ReadFull(input, pcm[kept:])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return 0, err
		}
		if read%frameBytes != 0 {
			return 0, ErrPartialFrame
		}
		count := (kept + read) / frameBytes
		if count >= s.length && s.energy > 0 {
			block := scores[:count-s.length+1]
			clear(block)
			for channel := range channels {
				s.scoreBlock(pcm[:kept+read], frameBytes, channel, block)
			}
			first := frames - int64(kept/frameBytes)
			for i, score := range block {
				if err := s.addScore(soundPeak{first + int64(i), score}); err != nil {
					return 0, err
				}
			}
		}
		frames += int64(read / frameBytes)
		if err != nil {
			// Flush a peak at the last possible start.
			return frames, s.addScore(soundPeak{})
		}
		copy(pcm[:overlap], pcm[len(pcm)-overlap:])
	}
}

func (s *soundCorrelator) scoreBlock(pcm []byte, frameBytes, channel int, scores []float64) {
	count := len(pcm) / frameBytes
	sample := func(i int) float64 {
		return float64(int16(binary.LittleEndian.Uint16(pcm[i*frameBytes+2*channel:])))
	}
	var active bool
	var sum, energy float64
	for i := range count {
		value := sample(i)
		active = active || value != 0
		s.spectrum[i] = complex(value, 0)
		if i < s.length {
			sum += value
			energy += value * value
		}
	}
	if !active {
		return
	}
	clear(s.spectrum[count:])
	fft(s.spectrum, s.roots)
	for i, value := range s.spectrum {
		product := value * s.template[i]
		s.spectrum[i] = complex(real(product), -imag(product))
	}
	fft(s.spectrum, s.roots)
	// The second forward FFT of the conjugate product gives the inverse's
	// real part after scaling. In this overlap, the dot products are complete.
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
		if next := i + s.length; next < count {
			leaving, entering := sample(i), sample(next)
			sum += entering - leaving
			energy += entering*entering - leaving*leaving
		}
	}
}

func (s *soundCorrelator) addScore(next soundPeak) error {
	switch {
	case next.score > s.previous.score:
		s.rising = true
		s.previous = next
	case next.score < s.previous.score:
		if s.rising && s.previous.score >= minSoundScore {
			if s.reserve != nil {
				if err := s.reserve(192); err != nil {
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

func (s *soundCorrelator) matches(rate int64, excluded func(int64, int64) bool) []SoundMatch {
	slices.SortFunc(s.peaks, func(a, b soundPeak) int {
		if order := cmp.Compare(b.score, a.score); order != 0 {
			return order
		}
		return cmp.Compare(a.frame, b.frame)
	})
	// Each bucket can hold at most one accepted peak. Check adjacent buckets
	// too so a peak near a boundary is still suppressed by a stronger neighbor.
	separation := max(int64(s.length/2), FrameAtMS(1, rate))
	accepted := make(map[int64]int64)
	var matches []SoundMatch
	for _, peak := range s.peaks {
		if excluded != nil && excluded(peak.frame, peak.frame+int64(s.length)) {
			continue
		}
		bucket := peak.frame / separation
		left, haveLeft := accepted[bucket-1]
		right, haveRight := accepted[bucket+1]
		if _, occupied := accepted[bucket]; occupied || haveLeft && peak.frame-left < separation || haveRight && right-peak.frame < separation {
			continue
		}
		accepted[bucket] = peak.frame
		matches = append(matches, SoundMatch{
			AnalysisSpan: AnalysisSpan{FloorMS(peak.frame, rate), DurationMS(peak.frame+int64(s.length), rate)},
			StartFrame:   peak.frame, EndFrame: peak.frame + int64(s.length),
			Score: peak.score, Uncertain: !s.centered || peak.score < confidentSoundScore,
		})
	}
	return matches
}

const reelSimilarityMaxFFT = 1 << 21

func ReelSampleFits(sampleFrames, sampleRate, targetFrames, targetRate int64) bool {
	length := outputFrames(sampleFrames, sampleRate, targetRate)
	return length > 0 && length <= min(targetFrames, reelSimilarityMaxFFT/2)
}

func (s SoundSample) reelMatches(input io.Reader, target audioInfo, pcmChannels int, excluded func(int64, int64) bool,
	reserve func(int64) error, check func() error) ([]SoundMatch, int64, error) {
	if !ReelSampleFits(s.window.Frames, s.window.SampleRate, target.Frames, target.SampleRate) {
		return nil, 0, ErrSimilarityUnavailable
	}
	length := s.window.OutputFrames(s.window.Frames, int(target.SampleRate))
	size := max(8192, 1<<bits.Len(uint(2*length-1)))
	// Roots, two spectra, scan PCM and scores total at most 52 bytes per bin.
	if err := reserve(int64(size) * 52); err != nil {
		return nil, 0, err
	}
	search, err := newSoundCorrelator(s, target.SampleRate, check)
	if err != nil {
		return nil, 0, err
	}
	search.reserve = reserve
	frames, err := search.scan(checkedReader{input, check}, target.Channels, pcmChannels)
	if err != nil {
		return nil, 0, err
	}
	if err := check(); err != nil {
		return nil, 0, err
	}
	return search.matches(target.SampleRate, excluded), frames, nil
}

func (s SoundSample) SearchReel(source io.Reader, label string, target ProbeResult, excluded func(int64, int64) bool) ([]SoundMatch, error) {
	var matches []SoundMatch
	available := int64(160 << 20)
	reserve := func(size int64) error {
		available -= size
		if available < 0 {
			return ErrSimilarityUnavailable
		}
		return nil
	}
	info, _, err := readAudio(source, label, func(input io.Reader, rate int64, channels, pcmChannels int) (int64, error) {
		if rate != target.SampleRate || channels != target.Channels {
			return 0, ErrReelSourceChanged
		}
		var frames int64
		var err error
		matches, frames, err = s.reelMatches(input, target.audioInfo, pcmChannels, excluded, reserve, func() error { return nil })
		return frames, err
	})
	if err == nil && (info.Digest != target.Digest || info.Frames != target.Frames) {
		err = ErrReelSourceChanged
	}
	return matches, err
}

func (a Audio) SearchReel(sample Audio, excluded func(int64, int64) bool, reserve func(int64) error, check func() error) ([]SoundMatch, error) {
	if !ReelSampleFits(sample.Frames(), StereoRate, a.Frames(), StereoRate) {
		return nil, ErrSimilarityUnavailable
	}
	dry, err := soundSample(sample.reelWindow(), check)
	if err != nil {
		return nil, err
	}
	matches, _, err := dry.reelMatches(bytes.NewReader(a.pcm), a.reelWindow().audioInfo, 2, excluded, reserve, check)
	return matches, err
}

func (s SoundSample) Digest() string { return s.window.Digest }
