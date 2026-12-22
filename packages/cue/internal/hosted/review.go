package hosted

import (
	"errors"
	"fmt"

	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/media"
	"github.com/lurkshark/cue/packages/cue/internal/project"
)

func reviewMeasurement(name string, measure func(*execution, media.Audio, int64, int64) (any, error)) func(*object) (starlark.Value, error) {
	return func(o *object) (starlark.Value, error) {
		return bind(o, name, func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			var value starlark.Value
			var start, end int64
			params := []any{"audio", &value}
			if name == "analyze" {
				params = append(params, "start_ms", &start, "end_ms", &end)
			}
			if err := starlark.UnpackArgs(b.Name(), args, kwargs, params...); err != nil {
				return nil, err
			}
			audio, err := audioValue(value)
			if err != nil {
				return nil, err
			}
			result, err := measure(o.host, audio, start, end)
			if err != nil {
				return nil, &Error{Operation: b.Name(), Err: err}
			}
			return summaryValue(thread, result)
		})
	}
}

func probeAudio(e *execution, audio media.Audio, _, _ int64) (any, error) {
	return audio.Probe(e.checkTime)
}

func analyzeAudio(e *execution, audio media.Audio, start, end int64) (any, error) {
	// Reuse the bounded in-memory source and reserve analyzer blocks and spectra.
	const analyzerScratch = 128 << 10
	if err := e.debitScratch(analyzerScratch); err != nil {
		return nil, err
	}
	return audio.Analyze(start, end, e.checkTime)
}

func audioWindows(e *execution, audio media.Audio, _, _ int64) (any, error) {
	frames := audio.Frames()
	if frames == 0 {
		return nil, errors.New("choose audio with at least one frame")
	}
	digest, err := audio.WAVDigest(e.checkTime)
	if err != nil {
		return nil, err
	}
	type window struct {
		media.AnalysisSpan
		project.ReviewSpan
		Label string `json:"label"`
	}
	duration := media.DurationMS(frames, media.StereoRate)
	var plan []window
	for span := range media.CoverageWindows(duration) {
		plan = append(plan, window{span, project.ReviewSpan{
			StartFrame: media.FrameAtMS(span.StartMS, media.StereoRate),
			EndFrame:   min(frames, media.FrameAtMS(span.EndMS, media.StereoRate)),
		}, fmt.Sprintf("Coverage window %d", len(plan)+1)})
	}
	return struct {
		Digest           string   `json:"digest"`
		Stage            string   `json:"stage"`
		SourceSampleRate int      `json:"source_sample_rate"`
		Plan             []window `json:"plan"`
		Guidance         string   `json:"guidance"`
	}{digest, audio.Metadata().Stage, media.StereoRate, plan,
		"Pass each frame range to audio.clip_frames and request listening with its label."}, nil
}

func termMatches(o *object) (starlark.Value, error) {
	return bind(o, "term_matches", func(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		var term, scene string
		var value starlark.Value = starlark.None
		if err := starlark.UnpackArgs(b.Name(), args, kwargs, "term", &term, "scene?", &scene, "audio?", &value); err != nil {
			return nil, err
		}
		view := o.view()
		matches, err := view.TermMatches(term, scene)
		if err != nil {
			return nil, &Error{Operation: b.Name(), Err: err}
		}
		if value != starlark.None {
			audio, err := audioValue(value)
			if err != nil {
				return nil, err
			}
			digest, err := audio.WAVDigest(o.host.checkTime)
			if err != nil {
				return nil, err
			}
			var spans []media.AudioSpan
			for span := range audio.Contributors() {
				if err := o.host.debitScratch(160); err != nil {
					return nil, err
				}
				spans = append(spans, span)
			}
			for i := range matches {
				if err := o.host.debitScratch(int64(len(spans)) * 160); err != nil {
					return nil, err
				}
				matches[i].MapTermTiming(spans, digest, audio.Metadata().Stage)
			}
		}
		return summaryValue(thread, struct {
			project.Identity
			Term    string              `json:"term"`
			Matches []project.TermMatch `json:"matches"`
		}{view.Identity, term, matches})
	})
}
