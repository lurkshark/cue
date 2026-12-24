package media

import (
	"encoding/binary"
	"errors"
	"fmt"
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

var ErrStemOverload = errors.New("stem or mix exceeds the signed PCM16 range")

// MixStems rounds each group once, then constructs the two deliverables from
// those exact PCM samples. Every artifact uses the same chapter clock.
func (d DialogueTimeline) MixStems(groups map[string][]PositionedTreatment, speech []SpeechActivitySpan, frames int64, reserve func(int64) error, check func() error) (map[string]Audio, map[string]float64, error) {
	stems := make(map[string]Audio, 6)
	peaks := make(map[string]float64, 6)
	var spans []AudioSpan
	for _, name := range []string{DialogueStem, EffectsStem, AmbienceStem, MusicStem} {
		var base Audio
		var fades []GainEnvelope
		if name == DialogueStem {
			base, fades = d.audio, d.fades
		}
		end := base.Frames()
		for _, p := range groups[name] {
			extent, err := p.Treatment.Extent(p.Frames())
			if err != nil {
				return nil, nil, err
			}
			end = max(end, p.StartFrame+extent)
		}
		stem, _, err := mixPlacements(base, groups[name], fades, speech, frames-end, reserve, check)
		if err != nil {
			return nil, nil, err
		}
		if stem.HasClipping() {
			return nil, nil, fmt.Errorf("%w: %s", ErrStemOverload, name)
		}
		stems[name] = stem
		for span := range stem.Contributors() {
			if span.SourceDigest == "" && (name != DialogueStem || span.ResultStart >= d.Frames()) {
				continue
			}
			if err := reserve(160); err != nil {
				return nil, nil, err
			}
			spans = append(spans, span)
		}
	}
	// The mix tail starts after the final source contribution in any group.
	lastSound := d.Frames()
	for _, span := range spans {
		lastSound = max(lastSound, span.ResultEnd)
	}
	if lastSound < frames {
		spans = append(spans, AudioSpan{ResultStart: lastSound, ResultEnd: frames})
	}
	if err := reserve(2 * frames * StereoFrameBytes); err != nil {
		return nil, nil, err
	}
	var unscored, master Audio
	unscored.pcm = make([]byte, frames*StereoFrameBytes)
	master.pcm = make([]byte, len(unscored.pcm))
	dialogue, effects, ambience, music := stems[DialogueStem], stems[EffectsStem], stems[AmbienceStem], stems[MusicStem]
	var groupPeaks [6]int
	for off := 0; off < len(master.pcm); off += 2 {
		if off%16384 == 0 {
			if err := check(); err != nil {
				return nil, nil, err
			}
		}
		d := int(pcm16(dialogue.pcm[off:]))
		e := int(pcm16(effects.pcm[off:]))
		a := int(pcm16(ambience.pcm[off:]))
		m := int(pcm16(music.pcm[off:]))
		u := d + e + a
		sum := u + m
		if u < math.MinInt16 || u > math.MaxInt16 {
			return nil, nil, fmt.Errorf("%w: %s", ErrStemOverload, UnscoredStem)
		}
		if sum < math.MinInt16 || sum > math.MaxInt16 {
			return nil, nil, fmt.Errorf("%w: %s", ErrStemOverload, MasterStem)
		}
		binary.LittleEndian.PutUint16(unscored.pcm[off:], uint16(int16(u)))
		binary.LittleEndian.PutUint16(master.pcm[off:], uint16(int16(sum)))
		for i, sample := range [...]int{d, e, a, m, u, sum} {
			groupPeaks[i] = max(groupPeaks[i], sample, -sample)
		}
	}
	for i, name := range []string{DialogueStem, EffectsStem, AmbienceStem, MusicStem, UnscoredStem, MasterStem} {
		peaks[name] = float64(groupPeaks[i]) / pcmFullScale
	}
	unscoredDigest, err := unscored.WAVDigest(check)
	if err != nil {
		return nil, nil, err
	}
	masterDigest, err := master.WAVDigest(check)
	if err != nil {
		return nil, nil, err
	}
	stems[UnscoredStem] = unscored.WithEditMap("mix", unscoredDigest, nil, nil)
	stems[MasterStem] = master.WithEditMap("mix", masterDigest, spans, nil)
	return stems, peaks, nil
}
