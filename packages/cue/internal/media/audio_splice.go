package media

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"math"
	"slices"
)

type AudioSpan struct {
	ResultStart, ResultEnd int64
	SourceStart, SourceEnd int64
	SourceDigest           string // Empty for explicit silence.
	SourceRef              string // Internal identity, independent of identical media bytes.
	Name                   string
}

func (s *AudioSpan) UnmarshalJSON(data []byte) error {
	var span struct {
		ResultStart  int64  `json:"result_start_frame"`
		ResultEnd    int64  `json:"result_end_frame"`
		SourceStart  int64  `json:"source_start_frame"`
		SourceEnd    int64  `json:"source_end_frame"`
		SourceDigest string `json:"source_digest"`
		Name         string `json:"name"`
	}
	if err := json.Unmarshal(data, &span); err != nil {
		return err
	}
	*s = AudioSpan{ResultStart: span.ResultStart, ResultEnd: span.ResultEnd, SourceStart: span.SourceStart,
		SourceEnd: span.SourceEnd, SourceDigest: span.SourceDigest, Name: span.Name}
	return nil
}

func (s AudioSpan) MarshalJSON() ([]byte, error) {
	type source struct {
		Digest string `json:"source_digest"`
		Start  int64  `json:"source_start_frame"`
		End    int64  `json:"source_end_frame"`
	}
	span := struct {
		Kind  string `json:"kind"`
		Start int64  `json:"result_start_frame"`
		End   int64  `json:"result_end_frame"`
		Name  string `json:"name,omitempty"`
		*source
	}{Kind: "gap", Start: s.ResultStart, End: s.ResultEnd, Name: s.Name}
	if s.SourceDigest != "" {
		span.Kind = "source"
		span.source = &source{s.SourceDigest, s.SourceStart, s.SourceEnd}
	}
	return json.Marshal(span)
}

type CutWarning struct {
	CutFrame       int64 `json:"cut_frame"`
	SuggestedFrame int64 `json:"suggested_frame"`
}

// Spans returns the contributors in the immediate selection's clock. A nil
// sequence indicates audio that has not been composed.
func (a Audio) Spans() iter.Seq[AudioSpan] {
	if a.spans == nil {
		return nil
	}
	return a.sourceSpans
}

func (a Audio) Contributors() iter.Seq[AudioSpan] { return a.sourceSpans }

func (a Audio) sourceSpans(yield func(AudioSpan) bool) {
	end := a.origin + a.Frames()
	if a.spans == nil {
		if a.Frames() > 0 {
			span := AudioSpan{ResultEnd: a.Frames()}
			if !a.gap {
				span.SourceDigest, span.SourceStart, span.SourceEnd = a.source.Digest, a.origin, end
				span.SourceRef = a.sourceRef
			}
			yield(span)
		}
		return
	}
	for _, span := range a.spans {
		start, stop := max(a.origin, span.ResultStart), min(end, span.ResultEnd)
		if start >= stop {
			continue
		}
		if span.SourceDigest != "" {
			span.SourceStart += start - span.ResultStart
			span.SourceEnd -= span.ResultEnd - stop
		}
		span.ResultStart, span.ResultEnd = start-a.origin, stop-a.origin
		if !yield(span) {
			return
		}
	}
}

// JoinPart starts after Gap silent frames or Overlap frames before the prior end.
type JoinPart struct {
	Audio   Audio
	Overlap int64
	Gap     int64
}

// JoinAudio renders an immutable splice, charging retained PCM and provenance
// to the caller before allocating them. Overlap regions never stack.
func JoinAudio(parts []JoinPart, reserve func(int64) error, check func() error) (Audio, error) {
	if len(parts) == 0 {
		return Audio{}, errors.New("join requires at least one audio part")
	}
	var frames, available int64
	for i, part := range parts {
		length := part.Audio.Frames()
		if part.Overlap < 0 || part.Overlap > available || part.Overlap > length {
			return Audio{}, fmt.Errorf("overlap before part %d exceeds the available frames or is negative", i+1)
		}
		if part.Gap < 0 || part.Gap > MaxStereoWAVFrames-frames || part.Gap != 0 && part.Overlap != 0 {
			return Audio{}, fmt.Errorf("invalid gap before part %d", i+1)
		}
		available = length - part.Overlap
		frames += part.Gap + available
		if frames > MaxStereoWAVFrames {
			return Audio{}, errors.New("joined audio exceeds the WAV frame limit")
		}
	}
	if err := reserve(frames * StereoFrameBytes); err != nil {
		return Audio{}, err
	}
	result := Audio{
		pcm: make([]byte, frames*StereoFrameBytes), stage: "preview", spans: []AudioSpan{},
		source: audioInfo{SampleRate: StereoRate, Channels: 2, Frames: frames},
	}
	var end int64
	addJoin := func(start, end int64) error {
		// Account for spare capacity in the growing slice.
		if err := reserve(32); err != nil {
			return err
		}
		result.joins = append(result.joins, AudioJoin{start, end})
		return nil
	}
	for _, part := range parts {
		// Include spare capacity from growing the span slice.
		const spanScratchBytes = 160
		start := end + part.Gap - part.Overlap
		if part.Gap > 0 {
			if err := reserve(spanScratchBytes); err != nil {
				return Audio{}, err
			}
			result.spans = append(result.spans, AudioSpan{ResultStart: end, ResultEnd: start})
			if end > 0 {
				if err := addJoin(end, end); err != nil {
					return Audio{}, err
				}
			}
		}
		if part.Audio.Frames() > 0 && end+part.Gap > 0 {
			if err := addJoin(start, end+part.Gap); err != nil {
				return Audio{}, err
			}
		}
		for join := range part.Audio.Joins() {
			if err := addJoin(start+join.Start, start+join.End); err != nil {
				return Audio{}, err
			}
		}
		if err := result.splicePCM(part.Audio, start, part.Overlap, reserve, check); err != nil {
			return Audio{}, err
		}
		for span := range part.Audio.sourceSpans {
			if err := reserve(spanScratchBytes); err != nil {
				return Audio{}, err
			}
			span.ResultStart += start
			span.ResultEnd += start
			result.spans = append(result.spans, span)
		}
		end = start + part.Audio.Frames()
	}
	slices.SortStableFunc(result.joins, func(a, b AudioJoin) int {
		return cmp.Compare(a.Start, b.Start)
	})
	digest := sha256.New()
	header := result.wavHeader()
	digest.Write(header[:])
	for start := 0; start < len(result.pcm); start += spliceBlockBytes {
		if err := check(); err != nil {
			return Audio{}, err
		}
		digest.Write(result.pcm[start:min(start+spliceBlockBytes, len(result.pcm))])
	}
	result.source.Digest = fmt.Sprintf("%x", digest.Sum(nil))
	return result, nil
}

const spliceBlockBytes = 32 << 10

func (a *Audio) splicePCM(source Audio, at, overlap int64, reserve func(int64) error, check func() error) error {
	dst, src := a.pcm[at*StereoFrameBytes:], source.pcm
	for frame := range overlap {
		if frame%(spliceBlockBytes/StereoFrameBytes) == 0 {
			if err := check(); err != nil {
				return err
			}
		}
		incoming, outgoing := overlapWeights(frame, overlap)
		for channel := range int64(2) {
			offset := frame*StereoFrameBytes + 2*channel
			sample := float64(pcm16(dst[offset:]))*outgoing + float64(pcm16(src[offset:]))*incoming
			if math.Abs(sample) > 32768 {
				if err := a.markClipped(at+frame, reserve); err != nil {
					return err
				}
			}
			binary.LittleEndian.PutUint16(dst[offset:], uint16(int16(min(32767, max(-32768, math.Round(sample))))))
		}
	}
	for start := int(overlap * StereoFrameBytes); start < len(src); start += spliceBlockBytes {
		if err := check(); err != nil {
			return err
		}
		end := min(start+spliceBlockBytes, len(src))
		copy(dst[start:end], src[start:end])
	}
	for frame, clipped := range source.clipped {
		if clipped {
			if err := a.markClipped(at+int64(frame), reserve); err != nil {
				return err
			}
		}
	}
	return check()
}

func overlapWeights(frame, overlap int64) (incoming, outgoing float64) {
	position := 0.5
	if overlap > 1 {
		position = float64(frame) / float64(overlap-1)
	}
	return math.Sincos(position * math.Pi / 2)
}

// audioLoop describes a repeated selection without allocating additional PCM.
type audioLoop struct {
	frames, stride, overlap, lastStart int64
}

func newAudioLoop(sourceFrames, frames, overlap int64) (audioLoop, error) {
	if sourceFrames <= 0 || frames <= 0 {
		return audioLoop{}, errors.New("a loop requires nonempty source and an end after its start")
	}
	if overlap < 0 || overlap > sourceFrames/3 {
		return audioLoop{}, errors.New("crossfade_ms must be nonnegative and the source must contain at least three fade lengths")
	}
	stride := sourceFrames - overlap
	// Start a new repetition only if the preceding one cannot reach the end.
	lastStart := (max(0, frames-sourceFrames) + stride - 1) / stride * stride
	return audioLoop{frames: frames, stride: stride, overlap: overlap, lastStart: lastStart}, nil
}

func (l audioLoop) sample(a Audio, frame int64) (left, right float64, clipped bool) {
	start := min(frame/l.stride*l.stride, l.lastStart)
	local := frame - start
	left, right, clipped = a.stereoSample(local)
	if start > 0 && local < l.overlap {
		incoming, outgoing := overlapWeights(local, l.overlap)
		priorLeft, priorRight, priorClipped := a.stereoSample(local + l.stride)
		left = priorLeft*outgoing + left*incoming
		right = priorRight*outgoing + right*incoming
		clipped = clipped && incoming != 0 || priorClipped && outgoing != 0
	}
	return left, right, clipped
}

func pcm16(pcm []byte) int16 { return int16(binary.LittleEndian.Uint16(pcm)) }

func (a Audio) Insert(at int64, material Audio, overlap int64, reserve func(int64) error, check func() error) (Audio, error) {
	if at < 0 || at > a.Frames() {
		return Audio{}, fmt.Errorf("choose an insertion point within the audio's %d frames", a.Frames())
	}
	if overlap < 0 {
		return Audio{}, errors.New("insertion overlap must be nonnegative")
	}
	return a.splice(at, at, material, overlap, reserve, check)
}

// Replace closes the half-open range and inserts material at its start. A
// zero-length material removes the range.
func (a Audio) Replace(start, end int64, material Audio, reserve func(int64) error, check func() error) (Audio, error) {
	if start < 0 || end <= start || end > a.Frames() {
		return Audio{}, fmt.Errorf("choose a nonempty cut range within the audio's %d frames", a.Frames())
	}
	return a.splice(start, end, material, 0, reserve, check)
}

func (a Audio) splice(start, end int64, material Audio, overlap int64, reserve func(int64) error, check func() error) (Audio, error) {
	var parts []JoinPart
	if start > 0 {
		parts = append(parts, JoinPart{Audio: a.selection(0, start)})
	}
	if material.Frames() > 0 {
		var precedingOverlap int64
		if start > 0 {
			precedingOverlap = overlap
		}
		parts = append(parts, JoinPart{Audio: material, Overlap: precedingOverlap})
	} else if overlap != 0 {
		return Audio{}, errors.New("insertion overlap requires nonempty material")
	}
	if end < a.Frames() {
		var precedingOverlap int64
		if material.Frames() > 0 {
			precedingOverlap = overlap
		}
		parts = append(parts, JoinPart{Audio: a.selection(end, a.Frames()), Overlap: precedingOverlap})
	}
	if len(parts) == 0 {
		parts = append(parts, JoinPart{}) // Removing the entire selection produces an empty render.
	} else if len(parts) == 1 && overlap != 0 {
		return Audio{}, errors.New("insertion overlap requires audio on both sides of a join")
	}
	result, err := JoinAudio(parts, reserve, check)
	if err != nil || overlap != 0 {
		return result, err
	}
	for _, cut := range []int64{start, end} {
		if len(result.warnings) > 0 && result.warnings[0].CutFrame == cut {
			continue
		}
		if warning, ok := a.cutWarning(cut); ok {
			result.warnings = append(result.warnings, warning)
		}
	}
	return result, nil
}

const quietCutPeak = 104 // About -50 dBFS.

func (a Audio) cutWarning(cut int64) (CutWarning, bool) {
	const searchFrames = StereoRate / 100
	if cut <= 0 || cut >= a.Frames() {
		return CutWarning{}, false
	}
	peak := a.boundaryPeak(cut)
	if peak <= quietCutPeak {
		return CutWarning{}, false
	}
	suggested := cut
	for delta := int64(1); delta <= searchFrames && peak > quietCutPeak; delta++ {
		for _, candidate := range []int64{cut - delta, cut + delta} {
			if candidate > 0 && candidate < a.Frames() {
				if level := a.boundaryPeak(candidate); level < peak {
					suggested, peak = candidate, level
				}
			}
		}
	}
	return CutWarning{CutFrame: cut, SuggestedFrame: suggested}, true
}

func (a Audio) boundaryPeak(cut int64) int {
	const sideFrames = 8
	start, end := max(0, cut-sideFrames), min(a.Frames(), cut+sideFrames)
	var peak int
	for offset := start * StereoFrameBytes; offset < end*StereoFrameBytes; offset += 2 {
		sample := int(pcm16(a.pcm[offset:]))
		peak = max(peak, sample, -sample)
	}
	return peak
}
