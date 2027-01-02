package scripthost

import (
	"context"
	"errors"
	"fmt"
	"math/bits"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/mix"
	"github.com/lurkshark/cue/packages/script"
)

func audioFrameLimit(audio project.ScriptAudio) error {
	return audioLimit(audio, Limit("audio_frames"))
}

func audioLimit(audio project.ScriptAudio, err error) error {
	if audio.ProgramMaster {
		return &MasteringLimit{err}
	}
	if audio.Playback.Scene != "" {
		return &AudioLimit{Scene: audio.Playback.Scene, Err: err}
	}
	return err
}

func audioReadError(call *script.Call, audio project.ScriptAudio, err error) error {
	if cause := context.Cause(call.Context); cause != nil {
		if errors.Is(cause, script.TimeLimit) {
			return audioLimit(audio, cause)
		}
		return cause
	}
	return err
}

func (h *host) audioReadOptions(call *script.Call, audio project.ScriptAudio) mix.ReadOptions {
	return mix.ReadOptions{Context: call.Context, BeforeDecode: func(frames int64) error {
		if err := call.Check(); err != nil {
			return err
		}
		if frames > h.limits.AudioFrames-h.decodedAudio {
			return audioFrameLimit(audio)
		}
		h.decodedAudio += frames
		h.audioWork.DecodedFrames += frames
		return nil
	}}
}

func passageAudio(value any) project.ScriptAudio {
	return value.(*script.Object).Data.(audioValue).ScriptAudio
}

func passageRange(start, end int64) map[string]any {
	return map[string]any{"start_frame": start, "end_frame": end, "start_ms": start / framesPerMS, "end_ms": durationMS(end)}
}

func (h *host) reviewAnalyze(call *script.Call) (any, error) {
	audio := passageAudio(call.Arguments["audio"])
	var interval mix.FrameInterval
	interval.End = audio.Value.Frames()
	for _, bound := range []struct {
		name string
		dest *int64
	}{{"start_ms", &interval.Start}, {"end_ms", &interval.End}} {
		if arg := call.Arguments[bound.name]; arg != nil {
			frame, err := argumentFrames(bound.name, arg)
			if err != nil {
				return nil, err
			}
			// The displayed duration rounds a fractional final millisecond up.
			if bound.name == "end_ms" {
				if ms, ok := arg.(int64); ok && ms == durationMS(audio.Value.Frames()) {
					frame = audio.Value.Frames()
				}
			}
			*bound.dest = frame
		}
	}
	options := h.audioReadOptions(call, audio)
	value, err := audio.ValueForRead(interval.Start, interval.End, options)
	if err != nil {
		return nil, audioReadError(call, audio, err)
	}
	analysis, err := mix.Analyze(value, &interval, options)
	if err != nil {
		return nil, audioReadError(call, audio, err)
	}
	result := passageRange(analysis.Start, analysis.End)
	result["duration_ms"] = durationMS(analysis.End - analysis.Start)
	result["sample_rate"] = int64(mix.WorkingRate)
	result["channel_peaks"], result["mono_peak"], result["rms"] = analysis.Channels, analysis.Mono, analysis.RMS
	quiet := make([]any, 0, len(analysis.QuietSpans))
	for _, span := range analysis.QuietSpans {
		quiet = append(quiet, passageRange(span.Start, span.End))
	}
	tones := make([]any, 0, len(analysis.Tones))
	for _, tone := range analysis.Tones {
		fields := passageRange(tone.Start, tone.End)
		fields["frequency_hz"], fields["concentration"] = tone.FrequencyHz, tone.Concentration
		tones = append(tones, fields)
	}
	attacks := make([]any, 0, len(analysis.Attacks))
	for _, attack := range analysis.Attacks {
		attacks = append(attacks, map[string]any{"frame": attack.Frame, "time_ms": attack.Frame / framesPerMS, "rise_db": attack.RiseDB})
	}
	result["quiet_spans"], result["tones"], result["attack_candidates"] = quiet, tones, attacks
	return jsonScriptValue(result)
}

func (h *host) reviewWindows(call *script.Call) (any, error) {
	audio := passageAudio(call.Arguments["audio"])
	focus := call.Arguments["focus"].(string)
	labels := map[string]string{"endings": "Ending", "attacks": "Attack", "tones": "Tone", "quiet": "Quiet span"}
	label, ok := labels[focus]
	if !ok {
		return nil, fmt.Errorf("focus must be endings, attacks, tones or quiet")
	}
	options := h.audioReadOptions(call, audio)
	value, err := audio.ValueForRead(0, audio.Value.Frames(), options)
	if err != nil {
		return nil, audioReadError(call, audio, err)
	}
	analysis, err := mix.Analyze(value, nil, options)
	if err != nil {
		return nil, audioReadError(call, audio, err)
	}
	var spans []mix.FrameInterval
	switch focus {
	case "endings":
		spans = analysis.Endings
	case "quiet":
		spans = analysis.QuietSpans
	case "tones":
		for _, tone := range analysis.Tones {
			spans = append(spans, tone.FrameInterval)
		}
	case "attacks":
		for _, attack := range analysis.Attacks {
			spans = append(spans, mix.FrameInterval{Start: attack.Frame, End: attack.Frame})
		}
	}
	const pad = 350 * framesPerMS
	windows := make([]any, 0, len(spans))
	for i, span := range spans {
		start, end := max(0, span.Start-pad), span.End+min(pad, audio.Value.Frames()-span.End)
		clip, err := passageClip(audio, start, end)
		if err != nil {
			return nil, err
		}
		fields := passageRange(start, end)
		fields["label"], fields["audio"] = fmt.Sprintf("%s %d", label, i+1), clip
		windows = append(windows, fields)
	}
	return windows, nil
}

func passageClip(audio project.ScriptAudio, start, end int64) (*script.Object, error) {
	clip, err := audio.Value.Clip(start, end)
	if err != nil {
		return nil, err
	}
	return audioObject(audio.ClipForPlayback(clip, start, end)), nil
}

func (h *host) reviewFind(call *script.Call) (any, error) {
	input := passageAudio(call.Arguments["sample"])
	target := passageAudio(call.Arguments["audio"])
	options := h.audioReadOptions(call, target)
	sample, err := input.ValueForRead(0, input.Value.Frames(), options)
	if err != nil {
		return nil, audioReadError(call, input, err)
	}
	value, err := target.ValueForRead(0, target.Value.Frames(), options)
	if err != nil {
		return nil, audioReadError(call, target, err)
	}
	debit := options.BeforeDecode
	releaseMemory := func() {}
	defer func() { releaseMemory() }()
	options.BeforeDecode = func(frames int64) error {
		if err := debit(frames); err != nil {
			return err
		}
		if sample.Frames() < 1 || sample.Frames() > target.Value.Frames() {
			return nil
		}
		// Correlation uses three complex buffers, PCM and scores at the FFT size.
		if sample.Frames() > h.limits.MemoryBytes/4 {
			return script.MemoryLimit
		}
		fftSize := max(int64(8192), int64(1)<<bits.Len64(uint64(2*sample.Frames()-1)))
		release, err := call.ReserveMemory(60*fftSize + 4*sample.Frames())
		if err == nil {
			releaseMemory = release
		}
		return err
	}
	matches, err := mix.SearchSound(value, sample, nil, options)
	if err != nil {
		return nil, audioReadError(call, target, err)
	}
	result := make([]any, 0, len(matches))
	for _, match := range matches {
		fields := passageRange(match.Start, match.End)
		fields["score"], fields["uncertain"] = match.Score, match.Uncertain
		result = append(result, fields)
	}
	return result, nil
}
