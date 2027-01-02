package playback

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"math"
)

// Value is an immutable audio recipe and a selection on its working clock.
type Value struct {
	media         *mediaSource
	shape         audioShape
	start, frames int64
	digest        [sha256.Size]byte
}

// Frames reports the length of v on the working clock.
func (v Value) Frames() int64 { return v.frames }

func (v Value) valid() bool { return v.media != nil || v.shape != nil }

// RecipeDigest identifies the input bytes and operations that produced v.
func (v Value) RecipeDigest() string {
	if !v.valid() {
		return ""
	}
	return fmt.Sprintf("%x", v.digest)
}

type recipeBytes []byte

func recipeFor(operation string) recipeBytes {
	return []byte("mix:" + operation + ":v1\x00")
}

func (r *recipeBytes) integer(value int64) {
	*r = binary.LittleEndian.AppendUint64(*r, uint64(value))
}

func (r *recipeBytes) number(value float64) {
	*r = binary.LittleEndian.AppendUint64(*r, math.Float64bits(value))
}

func (r *recipeBytes) input(v Value) { *r = append(*r, v.digest[:]...) }

func (r recipeBytes) value(shape audioShape, frames int64) Value {
	return Value{shape: shape, frames: frames, digest: sha256.Sum256(r)}
}

// Origins lists the source contributions for one frame on v's working clock.
func (v Value) Origins(frame int64) ([]Origin, error) {
	if !v.valid() {
		return nil, invalidValue("value")
	}
	if err := checkInteger("frame", frame, 0, v.frames-1); err != nil {
		return nil, err
	}
	return v.appendOrigins(nil, frame), nil
}

func (v Value) appendOrigins(origins []Origin, frame int64) []Origin {
	frame += v.start
	if v.media == nil {
		return v.shape.origins(origins, frame)
	}
	source := v.media
	return append(origins, Origin{
		Name: source.source.Name, Digest: fmt.Sprintf("%x", source.digest),
		SampleRate: source.clock.rate, Frame: source.clock.at(frame, workingRate),
	})
}

// Clip selects a nonempty range relative to v's first frame.
func (v Value) Clip(start, end int64) (Value, error) {
	if err := v.checkRange(start, end); err != nil {
		return Value{}, err
	}
	recipe := recipeFor("clip")
	recipe.input(v)
	recipe.integer(start)
	recipe.integer(end)
	return Value{
		media: v.media, shape: v.shape, start: v.start + start, frames: end - start,
		digest: sha256.Sum256(recipe),
	}, nil
}

// Read fills dst with the frames starting at start on v's working clock.
// A refused decode or changed source leaves dst untouched.
func (v Value) Read(start int64, dst []Frame, options ReadOptions) error {
	return v.ReadWithClipping(start, dst, options, nil)
}

// ReadWithClipping fills dst as Read does and calls onClip once per clipped channel
// sample if supplied. Reported positions are on the value's working clock.
func (v Value) ReadWithClipping(start int64, dst []Frame, options ReadOptions, onClip func(ClippedSample)) error {
	return v.readPreview(start, dst, options, previewReader{onClip: onClip})
}

func (v Value) readPreview(start int64, dst []Frame, options ReadOptions, reader previewReader) error {
	if !v.valid() {
		return invalidValue("value")
	}
	if err := checkInteger("start", start, 0, v.frames); err != nil {
		return err
	}
	if err := checkInteger("length", int64(len(dst)), 0, v.frames-start); err != nil {
		return err
	}
	if len(dst) == 0 {
		return options.check()
	}
	selected := frameRange{start, start + int64(len(dst))}
	session, err := v.prepareRead(selected, options, 1)
	if err != nil {
		return err
	}
	defer session.close()
	reader.input = v.openSamples(session, selected)
	reader.strict = reader.measure == nil && v.strictMixPCM()
	reader.options = options
	reader.at = start
	return reader.readFrames(dst)
}

// MP3Index returns a caller-owned copy of the reusable index, or nil for WAV.
func (v Value) MP3Index() []byte {
	if v.media == nil || v.media.mp3 == nil {
		return nil
	}
	return bytes.Clone(v.media.mp3.index)
}

func (v Value) plan(output frameRange) decodePlan {
	native := v.media.clock.window(output, workingRate)
	return v.media.planDecode(native, false)
}

func (v Value) render(input io.ReaderAt, output frameRange, plan decodePlan, options ReadOptions) (frameReader, error) {
	pcm, err := v.media.openPCM(input, plan, options)
	if err != nil {
		return nil, err
	}
	if v.media.clock.rate == workingRate {
		return pcm, nil
	}
	return newConverter(pcm, v.media.clock, workingRate, output, v.media.channels, ListeningAverage, options), nil
}

func (v Value) checkRange(start, end int64) error {
	if !v.valid() {
		return invalidValue("value")
	}
	if err := checkInteger("start", start, 0, v.frames); err != nil {
		return err
	}
	if start == v.frames {
		return fmt.Errorf("%w: start = %d, allowed range 0 to %d for a nonempty interval", ErrInvalidRange, start, v.frames-1)
	}
	return checkInteger("end", end, start+1, v.frames)
}
