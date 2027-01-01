package playback

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
)

// Value is an immutable recipe for a selection on the source's working clock.
type Value struct {
	media         *mediaSource
	start, frames int64
	digest        [sha256.Size]byte
}

// Frames reports the length of v on the working clock.
func (v Value) Frames() int64 { return v.frames }

// RecipeDigest identifies the input bytes and operations that produced v.
func (v Value) RecipeDigest() string {
	if v.media == nil {
		return ""
	}
	return fmt.Sprintf("%x", v.digest)
}

// Origins lists the source contributions for one frame on v's working clock.
func (v Value) Origins(frame int64) ([]Origin, error) {
	if v.media == nil || frame < 0 || frame >= v.frames {
		return nil, ErrInvalidRange
	}
	source := v.media
	return []Origin{{
		Name: source.source.Name, Digest: fmt.Sprintf("%x", source.digest),
		SampleRate: source.clock.rate, Frame: source.clock.at(v.start+frame, workingRate),
	}}, nil
}

// Clip selects a nonempty range relative to v's first frame.
func (v Value) Clip(start, end int64) (Value, error) {
	if v.media == nil || start < 0 || end <= start || end > v.frames {
		return Value{}, ErrInvalidRange
	}
	recipe := append([]byte("mix:clip:v1\x00"), v.digest[:]...)
	recipe = binary.LittleEndian.AppendUint64(recipe, uint64(start))
	recipe = binary.LittleEndian.AppendUint64(recipe, uint64(end))
	return Value{
		media: v.media, start: v.start + start, frames: end - start,
		digest: sha256.Sum256(recipe),
	}, nil
}

// Read fills dst with the frames starting at start on v's working clock.
// A refused decode or changed source leaves dst untouched.
func (v Value) Read(start int64, dst []Frame, options ReadOptions) error {
	if v.media == nil || start < 0 || start > v.frames || int64(len(dst)) > v.frames-start {
		return ErrInvalidRange
	}
	if len(dst) == 0 {
		return nil
	}
	input, err := v.media.reopen()
	if err != nil {
		return err
	}
	defer input.Close()

	output, plan := v.plan(start, int64(len(dst)))
	if err := reserve(options.BeforeDecode, plan.cost()); err != nil {
		return err
	}
	reader, err := v.render(input, output, plan)
	if err != nil {
		return named(v.media.source, err)
	}
	if err := reader.readFrames(dst); err != nil {
		return named(v.media.source, err)
	}
	return nil
}

// MP3Index returns a caller-owned copy of the reusable index, or nil for WAV.
func (v Value) MP3Index() []byte {
	if v.media == nil || v.media.mp3 == nil {
		return nil
	}
	return bytes.Clone(v.media.mp3.index)
}

func (v Value) plan(start, length int64) (frameRange, decodePlan) {
	output := frameRange{v.start + start, v.start + start + length}
	native := v.media.clock.window(output, workingRate)
	return output, v.media.planDecode(native, false)
}

func (v Value) render(input io.ReaderAt, output frameRange, plan decodePlan) (frameReader, error) {
	if output.start == output.end {
		return nil, nil
	}
	pcm, err := v.media.openPCM(input, plan)
	if err != nil {
		return nil, err
	}
	if v.media.clock.rate == workingRate {
		return pcm, nil
	}
	return newConverter(pcm, v.media.clock, workingRate, output, v.media.channels, ListeningAverage), nil
}
