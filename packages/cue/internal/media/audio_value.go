package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

const StereoFrameBytes = 4

var errAudioExtent = errors.New("audio does not match the recorded frame count")

type AudioTimeMap struct {
	StartFrame int64 `json:"start_frame"`
	EndFrame   int64 `json:"end_frame"`
}

type AudioMetadata struct {
	*ReelReport
	Digest           string       `json:"digest"`
	Stage            string       `json:"stage"`
	SourceSampleRate int64        `json:"source_sample_rate"`
	SourceChannels   int          `json:"source_channels"`
	SourceFrames     int64        `json:"source_frames"`
	SampleRate       int          `json:"sample_rate"`
	Channels         int          `json:"channels"`
	Frames           int64        `json:"frames"`
	TimeMap          AudioTimeMap `json:"time_map"`
	Warnings         []CutWarning `json:"warnings,omitempty"`
}

// Audio owns or shares read-only interleaved stereo PCM16 on the working clock.
type Audio struct {
	pcm        []byte
	source     audioInfo
	sourceRef  string
	stage      string
	origin     int64
	gap        bool
	spans      []AudioSpan // In the composed audio's original clock.
	joins      []AudioJoin // In the same clock as spans.
	warnings   []CutWarning
	reelLayout *ReelLayout
	reelReport *ReelReport
	clipped    []bool // Frames that lost headroom during processing.
}

func (a Audio) Frames() int64 { return int64(len(a.pcm) / StereoFrameBytes) }

// SameSelection compares views of the same immutable PCM range.
func (a Audio) SameSelection(b Audio) bool {
	return len(a.pcm) == len(b.pcm) && len(a.pcm) != 0 && &a.pcm[0] == &b.pcm[0]
}

func (a Audio) Metadata() AudioMetadata {
	return AudioMetadata{
		ReelReport: a.reelReport,
		Digest:     a.source.Digest, Stage: a.stage, SourceSampleRate: a.source.SampleRate,
		SourceChannels: a.source.Channels, SourceFrames: a.source.Frames,
		SampleRate: StereoRate, Channels: 2, Frames: a.Frames(),
		TimeMap: AudioTimeMap{a.origin, a.origin + a.Frames()}, Warnings: a.warnings,
	}
}

// StereoFrames rounds up the extent, retaining a fractional final frame.
func StereoFrames(frames, rate int64) int64 {
	return outputFrames(frames, rate, StereoRate)
}

// ReadReservedAudio charges working PCM for its retained lifetime and the
// decoded input only while converting it. Reserve accepts negative deltas.
func ReadReservedAudio(info ProbeResult, reserve func(int64) error, read func() (Audio, error)) (Audio, error) {
	working := StereoFrames(info.Frames, info.SampleRate) * StereoFrameBytes
	var decoded int64
	if info.SampleRate != StereoRate || info.Channels != 2 {
		channels := info.Channels
		if info.Format == "mp3" {
			channels = 2
		}
		decoded = info.Frames * int64(2*channels)
	}
	if err := reserve(working + decoded); err != nil {
		return Audio{}, err
	}
	audio, err := read()
	if err != nil {
		decoded += working
	}
	if decoded != 0 {
		_ = reserve(-decoded)
	}
	return audio, err
}

// ReadWorkingAudio validates and converts the entire bounded source at the same
// origin as full stereo playback. All subsequent clips index into that PCM.
func ReadWorkingAudio(source io.Reader, label string, expected ProbeResult, check func() error) (Audio, error) {
	var w Window
	info, _, err := readAudio(checkedReader{source, check}, label, func(input io.Reader, rate int64, channels, pcmChannels int) (int64, error) {
		if rate != expected.SampleRate || channels != expected.Channels || expected.Frames <= 0 {
			return 0, errAudioExtent
		}
		w.pcm = make([]byte, expected.Frames*int64(2*pcmChannels))
		w.pcmChannels = pcmChannels
		if _, err := io.ReadFull(checkedReader{input, check}, w.pcm); err != nil {
			return 0, err
		}
		var extra [1]byte
		if _, err := io.ReadFull(input, extra[:]); err != io.EOF {
			if err != nil {
				return 0, err
			}
			return 0, errAudioExtent
		}
		return expected.Frames, nil
	})
	if err != nil {
		return Audio{}, err
	}
	if info.Digest != expected.Digest {
		return Audio{}, errAudioExtent
	}
	w.audioInfo = info
	pcm := w.pcm
	if w.SampleRate != StereoRate || w.pcmChannels != 2 || w.Channels != 2 {
		frames := w.OutputFrames(w.Frames, StereoRate)
		pcm = make([]byte, 0, frames*StereoFrameBytes)
		for start := 0; start < frames; start += resampleBlockFrames {
			if err := check(); err != nil {
				return Audio{}, err
			}
			pcm, err = w.appendPCM(pcm, w.Frames, start, min(start+resampleBlockFrames, frames), StereoRate, 2, "")
			if err != nil {
				return Audio{}, err
			}
		}
	}
	return Audio{pcm: pcm, source: info, sourceRef: label, stage: "raw"}, nil
}

type checkedReader struct {
	io.Reader
	check func() error
}

func (r checkedReader) Read(p []byte) (int, error) {
	if err := r.check(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p[:min(len(p), 32<<10)])
}

func Silence(frames int64) Audio {
	a := Audio{pcm: make([]byte, frames*StereoFrameBytes), stage: "silence", gap: true,
		source: audioInfo{SampleRate: StereoRate, Channels: 2, Frames: frames}}
	header := a.wavHeader()
	digest := sha256.New()
	digest.Write(header[:])
	digest.Write(a.pcm)
	a.source.Digest = fmt.Sprintf("%x", digest.Sum(nil))
	return a
}

func (a Audio) Clip(start, end int64) (Audio, error) {
	if start < 0 || end <= start || end > a.Frames() {
		return Audio{}, fmt.Errorf("choose a nonempty frame range within the audio's %d frames", a.Frames())
	}
	return a.selection(start, end), nil
}

func (a Audio) selection(start, end int64) Audio {
	a.pcm = a.pcm[start*StereoFrameBytes : end*StereoFrameBytes]
	if a.clipped != nil {
		a.clipped = a.clipped[start:end]
	}
	a.origin += start
	a.warnings, a.reelLayout, a.reelReport = nil, nil, nil
	return a
}

func (a Audio) Gain(db float64, reserve func(int64) error, check func() error) (Audio, error) {
	// Larger multipliers already saturate every nonzero PCM16 sample.
	level := min(32768, math.Pow(10, db/20))
	return a.scale(func(int64) float64 { return level }, reserve, check)
}

func (a Audio) Fade(inFrames, outFrames int64, reserve func(int64) error, check func() error) (Audio, error) {
	frames := a.Frames()
	return a.scale(func(frame int64) float64 { return fadeLevel(frame, frames, inFrames, outFrames) }, reserve, check)
}

func fadeLevel(frame, frames, inFrames, outFrames int64) float64 {
	if frame < inFrames {
		return float64(frame) / float64(max(1, inFrames-1))
	}
	if remaining := frames - 1 - frame; remaining < outFrames {
		return float64(remaining) / float64(max(1, outFrames-1))
	}
	return 1
}

// scale applies a per-frame multiplier to both channels and saturates to PCM16.
func (a Audio) scale(multiplier func(frame int64) float64, reserve func(int64) error, check func() error) (Audio, error) {
	output := a
	output.reelLayout, output.reelReport = nil, nil
	output.pcm, output.stage, output.clipped = make([]byte, len(a.pcm)), "preview", nil
	for frame := range a.Frames() {
		if frame%4096 == 0 {
			if err := check(); err != nil {
				return Audio{}, err
			}
		}
		level := multiplier(frame)
		clipped := level != 0 && a.clipped != nil && a.clipped[frame]
		for channel := range int64(2) {
			offset := frame*StereoFrameBytes + 2*channel
			input := int16(binary.LittleEndian.Uint16(a.pcm[offset:]))
			sample := float64(input) * level
			clipped = clipped || math.Abs(sample) > 32768
			binary.LittleEndian.PutUint16(output.pcm[offset:], quantizePCM16(sample))
		}
		if clipped {
			if err := output.markClipped(frame, reserve); err != nil {
				return Audio{}, err
			}
		}
	}
	return output, nil
}

func (a *Audio) markClipped(frame int64, reserve func(int64) error) error {
	if a.clipped == nil {
		if err := reserve(a.Frames()); err != nil {
			return err
		}
		a.clipped = make([]bool, a.Frames())
	}
	a.clipped[frame] = true
	return nil
}

func (a Audio) HasClipping() bool {
	for _, clipped := range a.clipped {
		if clipped {
			return true
		}
	}
	return false
}

func (a Audio) wavHeader() [wavHeader]byte {
	var header [wavHeader]byte
	writeWAVHeader(header[:], int64(len(a.pcm)), StereoRate, 2)
	return header
}

func StereoWAVSize(frames int64) int64 {
	return wavHeader + frames*StereoFrameBytes
}

func (a Audio) WAV() []byte {
	header := a.wavHeader()
	wav := make([]byte, wavHeader, wavHeader+len(a.pcm))
	copy(wav, header[:])
	return append(wav, a.pcm...)
}

func (a Audio) WriteWAV(w io.Writer) error {
	header := a.wavHeader()
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(a.pcm)
	return err
}

func (a Audio) WritePCM(w io.Writer) error {
	_, err := w.Write(a.pcm)
	return err
}

func (a Audio) SamePCM(b Audio, start, end int64) bool {
	return start >= 0 && end <= min(a.Frames(), b.Frames()) &&
		bytes.Equal(a.pcm[start*StereoFrameBytes:end*StereoFrameBytes], b.pcm[start*StereoFrameBytes:end*StereoFrameBytes])
}

// WithEditMap describes the exact PCM as a new, source-mapped audio value.
// The supplied spans and warnings are immutable.
func (a Audio) WithEditMap(stage, digest string, spans []AudioSpan, warnings []CutWarning) Audio {
	a.reelLayout, a.reelReport = nil, nil
	a.origin, a.stage, a.spans, a.warnings = 0, stage, spans, warnings
	a.joins = nil
	a.source = audioInfo{Digest: digest, SampleRate: StereoRate, Channels: 2, Frames: a.Frames()}
	return a
}

// WithProgramWindow locates a PCM spool excerpt in its frozen program.
func (a Audio) WithProgramWindow(digest string, frames, start int64) Audio {
	a.source = audioInfo{Digest: digest, SampleRate: StereoRate, Channels: 2, Frames: frames}
	a.origin = start
	return a
}

// WithStoredIdentity shares the immutable samples on the saved asset's clock.
func (a Audio) WithStoredIdentity(ref, stage string, facts ProbeResult) Audio {
	return Audio{pcm: a.pcm, source: facts.audioInfo, sourceRef: ref, stage: stage}
}

// StoredSoundRef identifies audio read directly from the sound library.
func (a Audio) StoredSoundRef() string {
	if a.stage == "sound" {
		return a.sourceRef
	}
	return ""
}

// ReadStereoPCM reads a bounded region from a working stereo PCM spool.
func ReadStereoPCM(r io.Reader, frames int64, reserve func(int64) error, check func() error) (Audio, error) {
	if frames < 0 || frames > MaxStereoWAVFrames {
		return Audio{}, ErrWAVTooLarge
	}
	size := frames * StereoFrameBytes
	if err := reserve(size); err != nil {
		return Audio{}, err
	}
	pcm := make([]byte, size)
	if _, err := io.ReadFull(checkedReader{r, check}, pcm); err != nil {
		return Audio{}, err
	}
	return Audio{pcm: pcm, stage: "preview", source: audioInfo{SampleRate: StereoRate, Channels: 2, Frames: frames}}, nil
}

// WithReelLayout binds the occurrence metadata to this immutable render.
func (a Audio) WithReelLayout(layout ReelLayout) Audio {
	a.reelLayout = &layout
	return a
}

func (a Audio) ReelLayout() *ReelLayout { return a.reelLayout }
