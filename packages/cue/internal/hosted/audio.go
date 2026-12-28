package hosted

import (
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type Audition struct {
	Audio media.Audio
	Label string
}

type audioExecution struct {
	budget    Limits
	scratch   int64
	peak      int64
	spool     int64
	sources   map[string]media.Audio
	auditions []Audition
}

func (e *execution) checkTime() error { return CheckDeadline(e.deadline) }

func (e *execution) debitScratch(bytes int64) error {
	if bytes < 0 {
		e.audio.budget.ScratchBytes -= int(bytes)
		e.audio.scratch += bytes
		return nil
	}
	if bytes > int64(e.audio.budget.ScratchBytes) {
		return LimitError("scratch_bytes")
	}
	if err := e.checkTime(); err != nil {
		return err
	}
	if err := e.memory.reserve(uint64(bytes)); err != nil {
		return err
	}
	e.audio.budget.ScratchBytes -= int(bytes)
	e.audio.scratch += bytes
	e.audio.peak = max(e.audio.peak, e.audio.scratch)
	return nil
}

// programScratch releases intermediate audio at the end of one render unit.
func (e *execution) programScratch() (func(int64) error, func()) {
	var used int64
	return func(bytes int64) error {
			if err := e.debitScratch(bytes); err != nil {
				return err
			}
			used += bytes
			return nil
		}, func() {
			e.audio.budget.ScratchBytes += int(used)
			e.audio.scratch -= used
		}
}

func (e *execution) debitProgramSpool(delta int64) error {
	e.candidateMu.Lock()
	defer e.candidateMu.Unlock()
	// Bound aggregate temporary PCM for all live candidates to one RIFF extent.
	if delta > media.MaxStereoWAVFrames*media.StereoFrameBytes-e.audio.spool {
		return LimitError("program_spool_bytes")
	}
	if delta > 0 {
		if err := e.checkTime(); err != nil {
			return err
		}
	}
	e.audio.spool += delta
	return nil
}

func (e *execution) debitDecode(info media.ProbeResult) error {
	return e.debitDecodedFrames(info.Frames)
}

func (e *execution) debitDecodedFrames(frames int64) error {
	if frames > int64(e.audio.budget.DecodedFrames) {
		return LimitError("decoded_frames")
	}
	if err := e.checkTime(); err != nil {
		return err
	}
	e.audio.budget.DecodedFrames -= int(frames)
	return nil
}

func (e *execution) debitCapture(bytes int64) error {
	if bytes > int64(e.remaining) {
		return LimitError("snapshot bytes")
	}
	if err := e.checkTime(); err != nil {
		return err
	}
	e.remaining -= int(bytes)
	return nil
}

func takeAudio(o *object) (starlark.Value, error) {
	take := o.data.(project.Take)
	source, err := o.host.loadAudio(take.Ref, take.ProbeResult, func() (media.Audio, error) {
		return o.view().TakeAudio(take, o.host.checkTime)
	})
	if err != nil {
		return nil, err
	}
	return o.host.audioObject(source), nil
}

func (e *execution) loadAudio(ref string, info media.ProbeResult, load func() (media.Audio, error)) (media.Audio, error) {
	if err := e.requireCapability(project.RecipeAudioCapability); err != nil {
		return media.Audio{}, err
	}
	if source, ok := e.audio.sources[ref]; ok {
		return source, nil
	}
	if info.Frames <= 0 || info.SampleRate <= 0 {
		return media.Audio{}, &Error{Subject: &ref, Err: project.ErrReviewSource}
	}
	if err := e.debitDecode(info); err != nil {
		return media.Audio{}, err
	}
	source, err := media.ReadReservedAudio(info, e.debitScratch, func() (media.Audio, error) {
		source, err := load()
		if err != nil {
			return media.Audio{}, &Error{Subject: &ref, Err: err}
		}
		return source, nil
	})
	if err != nil {
		return media.Audio{}, err
	}
	if e.audio.sources == nil {
		e.audio.sources = make(map[string]media.Audio)
	}
	e.audio.sources[ref] = source
	return source, nil
}

func (e *execution) audioObject(a media.Audio) *object {
	return &object{host: e, family: "Audio", data: a}
}

func audioMethod(name string, call func(*object, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error)) func(*object) (starlark.Value, error) {
	return func(o *object) (starlark.Value, error) {
		return starlark.NewBuiltin(o.family+"."+name, func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			return call(o, b, args, kwargs)
		}), nil
	}
}

func audioClip(o *object, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var start, end int64
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "start", &start, "end", &end); err != nil {
		return nil, err
	}
	source := o.data.(media.Audio)
	clipRange := source.Clip
	if b.Name() == "Audio.clip" {
		clipRange = func(start, end int64) (media.Audio, error) {
			return clipAudioMillis(source, start, end)
		}
	}
	clip, err := clipRange(start, end)
	if err != nil {
		return nil, err
	}
	return o.host.audioObject(clip), nil
}

func audioSilence(o *object, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var ms int64
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "ms", &ms); err != nil {
		return nil, err
	}
	if ms <= 0 {
		return nil, errors.New("silence duration must be positive")
	}
	frames := media.FrameAtMS(ms, media.StereoRate)
	if frames > int64(o.host.audio.budget.ScratchBytes)/media.StereoFrameBytes {
		return nil, LimitError("scratch_bytes")
	}
	if err := o.host.debitScratch(frames * media.StereoFrameBytes); err != nil {
		return nil, err
	}
	return o.host.audioObject(media.Silence(frames)), nil
}

func audioGain(o *object, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var value starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "db", &value); err != nil {
		return nil, err
	}
	db, ok := starlark.AsFloat(value)
	if !ok || math.IsInf(db, 0) || math.IsNaN(db) {
		return nil, errors.New("gain must be a finite number of decibels")
	}
	if db == 0 {
		return o, nil
	}
	source := o.data.(media.Audio)
	if err := o.host.debitScratch(source.Frames() * media.StereoFrameBytes); err != nil {
		return nil, err
	}
	output, err := source.Gain(db, o.host.debitScratch, o.host.checkTime)
	if err != nil {
		return nil, err
	}
	return o.host.audioObject(output), nil
}

func audioFade(o *object, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var in, out int64
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "in_ms", &in, "out_ms", &out); err != nil {
		return nil, err
	}
	if in < 0 || out < 0 {
		return nil, errors.New("fade lengths must be nonnegative")
	}
	if in == 0 && out == 0 {
		return o, nil
	}
	source := o.data.(media.Audio)
	inFrames, outFrames := media.FrameAtMS(in, media.StereoRate), media.FrameAtMS(out, media.StereoRate)
	if inFrames > source.Frames() || outFrames > source.Frames()-inFrames {
		return nil, errors.New("fade lengths together exceed the audio's frames")
	}
	if err := o.host.debitScratch(source.Frames() * media.StereoFrameBytes); err != nil {
		return nil, err
	}
	output, err := source.Fade(inFrames, outFrames, o.host.debitScratch, o.host.checkTime)
	if err != nil {
		return nil, err
	}
	return o.host.audioObject(output), nil
}

func (e *execution) listen(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var value starlark.Value
	var label string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "audio", &value, "label", &label); err != nil {
		return nil, err
	}
	audio, err := audioValue(value)
	if err != nil {
		return nil, errors.New("listen requires an Audio value")
	}
	if !utf8.ValidString(label) || strings.TrimSpace(label) == "" {
		return nil, errors.New("listen requires a nonblank UTF-8 label")
	}
	return starlark.None, e.audition(audio, label)
}

func (e *execution) audition(audio media.Audio, label string) error {
	if err := e.requireCapability(project.RecipeAudioCapability); err != nil {
		return err
	}
	if audio.Frames() == 0 {
		return errors.New("listen requires audio with at least one frame")
	}
	if audio.Frames() > int64(e.audio.budget.AudioFrames) {
		return LimitError("audio_frames")
	}
	if err := e.debitScratch(media.StereoWAVSize(audio.Frames())); err != nil {
		return err
	}
	// Keep auditions small enough to retain until the bounded receipt is built.
	if err := e.debitCapture(int64(len(label)) + 256); err != nil {
		return err
	}
	e.audio.budget.AudioFrames -= int(audio.Frames())
	e.audio.auditions = append(e.audio.auditions, Audition{audio, label})
	return nil
}
