package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"iter"
)

var ErrAnalysisRange = errors.New("choose a nonempty range within the audio duration")

func (a Audio) WAVDigest(check func() error) (string, error) {
	hash := sha256.New()
	header := a.wavHeader()
	hash.Write(header[:])
	const blockBytes = 32 << 10
	for offset := 0; offset < len(a.pcm); offset += blockBytes {
		if err := check(); err != nil {
			return "", err
		}
		hash.Write(a.pcm[offset:min(offset+blockBytes, len(a.pcm))])
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func (a Audio) Probe(check func() error) (ProbeResult, error) {
	measurement, err := measurePCM(checkedReader{bytes.NewReader(a.pcm), check}, 2, nil)
	if err != nil {
		return ProbeResult{}, err
	}
	digest, err := a.WAVDigest(check)
	return ProbeResult{
		audioInfo: audioInfo{SampleRate: StereoRate, Channels: 2, Frames: measurement.Frames,
			DurationMS: DurationMS(measurement.Frames, StereoRate), Digest: digest},
		Format: "wav", Peak: measurement.Peak, DownmixedPeak: measurement.DownmixedPeak,
	}, err
}

func (a Audio) Analyze(startMS, endMS int64, check func() error) (SignalAnalysis, error) {
	clock := audioInfo{SampleRate: StereoRate, Frames: a.Frames(), DurationMS: DurationMS(a.Frames(), StereoRate)}
	if startMS < 0 || endMS <= startMS || endMS > clock.DurationMS {
		return SignalAnalysis{}, ErrAnalysisRange
	}
	start, end, valid := clock.WindowAtMS(startMS, endMS)
	if !valid {
		return SignalAnalysis{}, ErrAnalysisRange
	}
	analysis := newSignalAnalyzer(StereoRate, 2, start, end, endMS)
	pcm := bytes.NewReader(a.pcm[start*StereoFrameBytes : end*StereoFrameBytes])
	err := analysis.measure(checkedReader{pcm, check}, 2, true)
	return analysis.result, err
}

// QuietSpans measures the louder channel of each block on the stereo working clock.
func (a Audio) QuietSpans(check func() error) ([]AnalysisSpan, error) {
	analysis := newSignalAnalyzer(StereoRate, 2, 0, a.Frames(), DurationMS(a.Frames(), StereoRate))
	err := analysis.measure(checkedReader{bytes.NewReader(a.pcm), check}, 2, false)
	return analysis.result.QuietSpans, err
}

// QuietCut checks both channels on either side of the exact working-frame cut.
func (a Audio) QuietCut(frame int64) bool {
	return frame >= 0 && frame <= a.Frames() && a.boundaryPeak(frame) <= quietCutPeak
}

// CoverageWindows yields overlapping half-open windows through the exact EOF
// represented by the supplied duration rounded up to milliseconds.
func CoverageWindows(durationMS int64) iter.Seq[AnalysisSpan] {
	return func(yield func(AnalysisSpan) bool) {
		const widthMS, strideMS = 20000, 18000
		for start := int64(0); start < durationMS; start += strideMS {
			end := min(start+widthMS, durationMS)
			if !yield(AnalysisSpan{StartMS: start, EndMS: end}) || end == durationMS {
				return
			}
		}
	}
}

// ComparePCM visits contiguous chapter frame ranges that differ between two
// working WAVs. A change to the extent is audible as a different boundary.
func (a Audio) ComparePCM(other Audio, check func() error, visit func(start, end int64) error) error {
	common := min(a.Frames(), other.Frames())
	start := int64(-1)
	for frame := range common {
		if frame%4096 == 0 {
			if err := check(); err != nil {
				return err
			}
		}
		offset := frame * StereoFrameBytes
		if binary.LittleEndian.Uint32(a.pcm[offset:]) != binary.LittleEndian.Uint32(other.pcm[offset:]) {
			if start < 0 {
				start = frame
			}
		} else if start >= 0 {
			if err := visit(start, frame); err != nil {
				return err
			}
			start = -1
		}
	}
	if end := max(a.Frames(), other.Frames()); start >= 0 || common < end {
		if start < 0 {
			start = common
		}
		return visit(start, end)
	}
	return check()
}
