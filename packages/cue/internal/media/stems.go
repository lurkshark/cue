package media

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

const (
	DialogueStem = "dialogue"
	EffectsStem  = "effects"
	AmbienceStem = "ambience"
	MusicStem    = "music"
	UnscoredStem = "unscored"
	MasterStem   = "master"
)

var stemNames = [...]string{DialogueStem, EffectsStem, AmbienceStem, MusicStem, UnscoredStem, MasterStem}

var ErrStemOverload = errors.New("stem or mix exceeds the signed PCM16 range")

// MixStems quantizes each group before adding it to the unscored and master
// PCM. Each writer receives a complete WAV. With no writers only the master
// PCM is retained, for callers that need an audio value.
func (d DialogueTimeline) MixStems(groups map[string][]PositionedTreatment, speech []SpeechActivitySpan, frames int64,
	writers map[string]io.Writer, reserve func(int64) error, check func() error) (Audio, []AudioSpan, map[string]float64, error) {
	var master Audio
	if len(writers) == 0 {
		if err := reserve(frames * StereoFrameBytes); err != nil {
			return Audio{}, nil, nil, err
		}
		master.pcm = make([]byte, frames*StereoFrameBytes)
	}
	var mixers [4]placementMixer
	var spans []AudioSpan
	lastSound := d.Frames()
	for i, name := range stemNames[:len(mixers)] {
		var base mixBase
		var fades []GainEnvelope
		if name == DialogueStem {
			base, fades = d.base, d.fades
		}
		m, err := newPlacementMixer(base, groups[name], fades, speech, reserve)
		if err != nil {
			return Audio{}, nil, nil, err
		}
		mixers[i] = m
		defer mixers[i].release()
		if err := appendPlacementMixSpans(&spans, base.contributors(), groups[name], reserve); err != nil {
			return Audio{}, nil, nil, err
		}
		lastSound = max(lastSound, m.lastSound)
	}
	if lastSound < frames {
		spans = append(spans, AudioSpan{ResultStart: lastSound, ResultEnd: frames})
	}
	const blockBytes = mixBlockFrames * StereoFrameBytes
	const scratchBytes = int64(mixBlockFrames*16 + len(stemNames)*blockBytes)
	if err := reserve(scratchBytes); err != nil {
		return Audio{}, nil, nil, err
	}
	defer func() { _ = reserve(-scratchBytes) }()

	var header [wavHeader]byte
	writeWAVHeader(header[:], frames*StereoFrameBytes, StereoRate, 2)
	for _, name := range stemNames {
		if w := writers[name]; w != nil {
			if _, err := w.Write(header[:]); err != nil {
				return Audio{}, nil, nil, err
			}
		}
	}
	var pcm [len(stemNames)][blockBytes]byte
	var sum [mixBlockFrames][2]float64
	var peaks [len(stemNames)]int
	var overflow [4]bool
	var sumOverflow string
	for start := int64(0); start < frames; start += mixBlockFrames {
		if err := check(); err != nil {
			return Audio{}, nil, nil, err
		}
		end := min(frames, start+mixBlockFrames)
		n := (end - start) * StereoFrameBytes
		for i := range mixers {
			if start >= mixers[i].lastSound {
				clear(pcm[i][:n])
				continue
			}
			err := mixers[i].block(pcm[i][:n], sum[:end-start], start, end, func(_ int64, sample float64) error {
				overflow[i] = overflow[i] || clipsMixSample(sample)
				return nil
			})
			if err != nil {
				return Audio{}, nil, nil, err
			}
		}
		for off := int64(0); off < n; off += 2 {
			d := int(pcm16(pcm[0][off:]))
			e := int(pcm16(pcm[1][off:]))
			a := int(pcm16(pcm[2][off:]))
			m := int(pcm16(pcm[3][off:]))
			u := d + e + a
			total := u + m
			if sumOverflow == "" {
				switch {
				case u < math.MinInt16 || u > math.MaxInt16:
					sumOverflow = UnscoredStem
				case total < math.MinInt16 || total > math.MaxInt16:
					sumOverflow = MasterStem
				}
			}
			for i, sample := range [...]int{d, e, a, m, u, total} {
				peaks[i] = max(peaks[i], sample, -sample)
			}
			binary.LittleEndian.PutUint16(pcm[4][off:], uint16(int16(u)))
			binary.LittleEndian.PutUint16(pcm[5][off:], uint16(int16(total)))
		}
		for i, name := range stemNames {
			if w := writers[name]; w != nil {
				if _, err := w.Write(pcm[i][:n]); err != nil {
					return Audio{}, nil, nil, err
				}
			}
		}
		if len(writers) == 0 {
			copy(master.pcm[start*StereoFrameBytes:], pcm[5][:n])
		}
	}
	for i, clipped := range overflow {
		if clipped {
			return Audio{}, nil, nil, fmt.Errorf("%w: %s", ErrStemOverload, stemNames[i])
		}
	}
	if sumOverflow != "" {
		return Audio{}, nil, nil, fmt.Errorf("%w: %s", ErrStemOverload, sumOverflow)
	}
	levels := make(map[string]float64, len(stemNames))
	for i, name := range stemNames {
		levels[name] = float64(peaks[i]) / pcmFullScale
	}
	if len(writers) == 0 {
		digest, err := master.WAVDigest(check)
		if err != nil {
			return Audio{}, nil, nil, err
		}
		master = master.WithEditMap("mix", digest, spans, nil)
	}
	return master, spans, levels, nil
}
