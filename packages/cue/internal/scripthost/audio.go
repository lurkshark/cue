package scripthost

import (
	"fmt"
	"math"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/mix"
	"github.com/lurkshark/cue/packages/script"
)

const audioUnits = "Whole milliseconds or exact working frames at 48 kHz through frames(n)"
const framesPerMS = mix.WorkingRate / 1000

type audioValue struct{ project.ScriptAudio }
type frameTime int64

func (a audioValue) result() (any, error) {
	return map[string]any{"frames": a.Value.Frames(), "duration_ms": durationMS(a.Value.Frames())}, nil
}

func (t frameTime) result() (any, error) { return int64(t), nil }

func durationMS(frames int64) int64 {
	duration := frames / framesPerMS
	if frames%framesPerMS != 0 {
		duration++
	}
	return duration
}

func audioObject(audio project.ScriptAudio) *script.Object {
	return &script.Object{Type: "Audio", Data: audioValue{audio}}
}

func editedAudio(value mix.Value, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return audioObject(project.ScriptAudio{Value: value, Origin: project.AudioOrigin{Kind: "edit"}}), nil
}

func framesOperation() script.Operation {
	return document(authoringMethod([]script.Parameter{parameter("n", "int", false)}, false, func(call *script.Call) (any, error) {
		n, ok := call.Arguments["n"].(int64)
		if !ok {
			return nil, fmt.Errorf("n must fit in a signed 64-bit frame count")
		}
		return &script.Object{Type: "frames", Data: frameTime(n)}, nil
	}), "frames(n)", "Express an exact frame count for an audio time argument.", "frame time", audioUnits, `report(audio.silence(frames(96)).frames)`)
}

func timeParameter(name string, optional bool) script.Parameter {
	return script.Parameter{Name: name, Types: []string{"int", "frames"}, Optional: optional}
}

func numberParameter(name string, optional bool) script.Parameter {
	return script.Parameter{Name: name, Types: []string{"int", "float"}, Optional: optional}
}

func argumentFrames(name string, value any) (int64, error) {
	switch value := value.(type) {
	case nil:
		return 0, nil
	case int64:
		if value >= math.MinInt64/framesPerMS && value <= math.MaxInt64/framesPerMS {
			return value * framesPerMS, nil
		}
	case *script.Object:
		if frames, ok := value.Data.(frameTime); ok {
			return int64(frames), nil
		}
	}
	return 0, fmt.Errorf("%s must be whole milliseconds or exact frames within the signed 64-bit frame range", name)
}

func argumentNumber(name string, value any) (float64, error) {
	switch value := value.(type) {
	case int64:
		return float64(value), nil
	case float64:
		return value, nil
	}
	return 0, fmt.Errorf("%s must be a number", name)
}

func audioExample(expression string) string {
	return "a = audio.silence(200)\nb = audio.silence(20)\nreport((" + expression + ").frames)"
}

func (h *host) audioTypes(types map[string]script.ObjectType) {
	types["frames"] = script.ObjectType{}
	types["Audio"] = withSummary(audioMembers(), "Audio", "report(audio.silence(20).summary())")
	types["audio"] = script.ObjectType{Members: map[string]script.Operation{
		"silence": document(authoringMethod([]script.Parameter{timeParameter("ms", false)}, false, func(call *script.Call) (any, error) {
			frames, err := argumentFrames("ms", call.Arguments["ms"])
			if err != nil {
				return nil, err
			}
			return editedAudio(mix.Silence(frames))
		}), "audio.silence(ms)", "Describe silent stereo audio.", "Audio", audioUnits, "report(audio.silence(20).frames)"),
		"concat": document(authoringMethod([]script.Parameter{
			{Name: "clips", Types: []string{"list", "tuple"}}, timeParameter("gap_ms", true), timeParameter("crossfade_ms", true),
		}, false, concatAudio), "audio.concat(clips, gap_ms=0, crossfade_ms=0)", "Join clips in order with gaps or equal-power crossfades.",
			"Audio", audioUnits, audioExample("audio.concat([a, b], gap_ms=10)")),
	}}
	types["take"] = withSummary(h.takeMembers(), "take", requiring(`report(project.take("first").summary())`, savedTakeRequired))
	types["sound"] = withSummary(h.soundMembers(), "sound", requiring(`report(project.sound("bell").summary())`, savedSoundRequired))
}

func audioMembers() map[string]script.Operation {
	members := map[string]script.Operation{
		"frames": document(memberProperty(func(call *script.Call) (any, error) {
			return call.Receiver.Data.(audioValue).Value.Frames(), nil
		}), "Audio.frames", "Read the exact length on the working clock.", "integer", "Frames at 48 kHz", "report(audio.silence(20).frames)"),
		"duration_ms": document(memberProperty(func(call *script.Call) (any, error) {
			return durationMS(call.Receiver.Data.(audioValue).Value.Frames()), nil
		}), "Audio.duration_ms", "Read the duration rounded up to a whole millisecond.", "integer", "Milliseconds", "report(audio.silence(frames(97)).duration_ms)"),
	}
	endpoints := []script.Parameter{timeParameter("start_ms", false), timeParameter("end_ms", false)}
	overlap := timeParameter("crossfade_ms", true)
	members["clip"] = audioTransform("clip(start_ms, end_ms)", "Keep a half-open interval of audio.", audioUnits, "a.clip(10, 20)", endpoints, clipAudio)
	members["repeat"] = audioTransform("repeat(count, crossfade_ms=0)", "Repeat audio with optional equal-power crossfades.", audioUnits,
		"a.repeat(2, crossfade_ms=5)", []script.Parameter{parameter("count", "int", false), overlap}, repeatAudio)
	members["remove"] = audioTransform("remove(start_ms, end_ms, crossfade_ms=0)", "Remove an interval and close the gap.", audioUnits,
		"a.remove(20, 40, crossfade_ms=5)", []script.Parameter{endpoints[0], endpoints[1], overlap}, spliceAudio)
	members["insert"] = audioTransform("insert(at_ms, audio, crossfade_ms=0)", "Insert audio at a frame boundary.", audioUnits,
		"a.insert(50, b, crossfade_ms=5)", []script.Parameter{timeParameter("at_ms", false), parameter("audio", "Audio", false), overlap}, insertAudio)
	members["replace"] = audioTransform("replace(start_ms, end_ms, audio, crossfade_ms=0)", "Replace an interval with other audio.", audioUnits,
		"a.replace(20, 40, b, crossfade_ms=5)", []script.Parameter{endpoints[0], endpoints[1], parameter("audio", "Audio", false), overlap}, spliceAudio)
	members["mix"] = audioTransform("mix(other, at_ms=0)", "Sum another clip at a frame boundary and retain both tails.", audioUnits,
		"a.mix(b, at_ms=15)", []script.Parameter{parameter("other", "Audio", false), timeParameter("at_ms", true)}, mixAudio)
	members["fade"] = audioTransform("fade(in_ms=0, out_ms=0)", "Set linear fades at the start and end.", audioUnits,
		"a.fade(in_ms=10, out_ms=10)", []script.Parameter{timeParameter("in_ms", true), timeParameter("out_ms", true)}, fadeAudio)
	members["envelope"] = audioTransform("envelope(start_ms, end_ms, gain_db, fade_ms=0)", "Set gain in an interval with optional fades.", audioUnits+" and decibels",
		"a.envelope(20, 40, -6, fade_ms=5)", []script.Parameter{endpoints[0], endpoints[1], numberParameter("gain_db", false), timeParameter("fade_ms", true)}, envelopeAudio)
	members["pan"] = audioTransform("pan(position, end=None)", "Balance stereo from left (-1) to right (1), with an optional moving pan.",
		"Stereo balance from -1 to 1", "a.pan(-0.5, end=0.5)", []script.Parameter{numberParameter("position", false), {Name: "end", Types: []string{"int", "float", "NoneType"}, Optional: true}}, panAudio)
	members["reflections"] = audioTransform("reflections(taps)", "Add delayed mono returns with level, pan and optional low-pass.", audioUnits+" with decibels and hertz",
		`a.reflections([{"delay_ms":10, "gain_db":-6, "pan":0, "lowpass_hz":4000}])`, []script.Parameter{{Name: "taps", Types: []string{"list", "tuple"}}}, reflectAudio)
	for _, setting := range []struct {
		name, argument, description, units, example string
		apply                                       func(mix.Value, float64) (mix.Value, error)
	}{
		{"gain", "db", "Change the audio level.", "Decibels", "a.gain(-3)", mix.Value.Gain},
		{"lowpass", "hz", "Attenuate frequencies above the cutoff.", "Hertz", "a.lowpass(800)", mix.Value.Lowpass},
		{"highpass", "hz", "Attenuate frequencies below the cutoff.", "Hertz", "a.highpass(120)", mix.Value.Highpass},
		{"width", "amount", "Change stereo width, with zero producing mono.", "Stereo width multiplier", "a.width(0.5)", mix.Value.Width},
	} {
		members[setting.name] = audioTransform(setting.name+"("+setting.argument+")", setting.description, setting.units, setting.example,
			[]script.Parameter{numberParameter(setting.argument, false)}, func(v mix.Value, args map[string]any) (mix.Value, error) {
				value, err := argumentNumber(setting.argument, args[setting.argument])
				if err != nil {
					return mix.Value{}, err
				}
				return setting.apply(v, value)
			})
	}
	return members
}

func audioTransform(signature, description, units, example string, params []script.Parameter,
	transform func(mix.Value, map[string]any) (mix.Value, error)) script.Operation {
	return document(authoringMethod(params, false, func(call *script.Call) (any, error) {
		if _, err := call.ReserveMemory(256); err != nil {
			return nil, err
		}
		audio := call.Receiver.Data.(audioValue).ScriptAudio
		value, err := transform(audio.Value, call.Arguments)
		if err != nil {
			return nil, err
		}
		if signature == "clip(start_ms, end_ms)" {
			start, end, _ := framesPair(call.Arguments, "start_ms", "end_ms")
			return audioObject(audio.ClipForPlayback(value, start, end)), nil
		}
		return audioObject(audio.EditedForPlayback(value)), nil
	}), "Audio."+signature, description, "Audio", units, audioExample(example))
}

func framesPair(args map[string]any, first, second string) (int64, int64, error) {
	a, err := argumentFrames(first, args[first])
	if err != nil {
		return 0, 0, err
	}
	b, err := argumentFrames(second, args[second])
	return a, b, err
}

func clipAudio(v mix.Value, args map[string]any) (mix.Value, error) {
	start, end, err := framesPair(args, "start_ms", "end_ms")
	if err != nil {
		return mix.Value{}, err
	}
	return v.Clip(start, end)
}

func repeatAudio(v mix.Value, args map[string]any) (mix.Value, error) {
	count, ok := args["count"].(int64)
	if !ok {
		return mix.Value{}, fmt.Errorf("count must fit in a signed 64-bit integer")
	}
	overlap, err := argumentFrames("crossfade_ms", args["crossfade_ms"])
	if err != nil {
		return mix.Value{}, err
	}
	return v.Repeat(count, overlap)
}

func spliceAudio(v mix.Value, args map[string]any) (mix.Value, error) {
	start, end, err := framesPair(args, "start_ms", "end_ms")
	if err != nil {
		return mix.Value{}, err
	}
	overlap, err := argumentFrames("crossfade_ms", args["crossfade_ms"])
	if err != nil {
		return mix.Value{}, err
	}
	if _, err := v.Clip(start, end); err != nil {
		return mix.Value{}, err
	}
	if overlap < 0 {
		return mix.Value{}, fmt.Errorf("crossfade must be nonnegative")
	}
	inserted, replace := args["audio"].(*script.Object)
	if overlap == 0 {
		if replace {
			return v.Replace(start, end, inserted.Data.(audioValue).Value)
		}
		return v.Remove(start, end)
	}
	var parts []mix.JoinPart
	if start > 0 {
		head, _ := v.Clip(0, start)
		parts = append(parts, mix.JoinPart{Value: head})
	}
	if replace {
		material := inserted.Data.(audioValue).Value
		if material.Frames() != 0 {
			parts = appendCrossfade(parts, material, overlap)
		}
	}
	if end < v.Frames() {
		tail, _ := v.Clip(end, v.Frames())
		parts = appendCrossfade(parts, tail, overlap)
	}
	if len(parts) == 0 {
		return mix.Silence(0)
	}
	return mix.Concat(parts)
}

func appendCrossfade(parts []mix.JoinPart, value mix.Value, overlap int64) []mix.JoinPart {
	if len(parts) == 0 {
		overlap = 0
	}
	return append(parts, mix.JoinPart{Value: value, Overlap: overlap})
}

func insertAudio(v mix.Value, args map[string]any) (mix.Value, error) {
	at, overlap, err := framesPair(args, "at_ms", "crossfade_ms")
	if err != nil {
		return mix.Value{}, err
	}
	return v.Insert(at, args["audio"].(*script.Object).Data.(audioValue).Value, overlap)
}

func mixAudio(v mix.Value, args map[string]any) (mix.Value, error) {
	at, err := argumentFrames("at_ms", args["at_ms"])
	if err != nil {
		return mix.Value{}, err
	}
	return mix.Mix(v, []mix.PlacedSound{{Value: args["other"].(*script.Object).Data.(audioValue).Value, Start: at}})
}

func fadeAudio(v mix.Value, args map[string]any) (mix.Value, error) {
	in, out, err := framesPair(args, "in_ms", "out_ms")
	if err != nil {
		return mix.Value{}, err
	}
	return v.Fade(in, out)
}

func envelopeAudio(v mix.Value, args map[string]any) (mix.Value, error) {
	start, end, err := framesPair(args, "start_ms", "end_ms")
	if err != nil {
		return mix.Value{}, err
	}
	fade, err := argumentFrames("fade_ms", args["fade_ms"])
	if err != nil {
		return mix.Value{}, err
	}
	gain, err := argumentNumber("gain_db", args["gain_db"])
	if err != nil {
		return mix.Value{}, err
	}
	return v.Envelope([]mix.EnvelopeInterval{{Start: start, End: end, Target: math.Pow(10, gain/20), FadeIn: fade, FadeOut: fade}})
}

func panAudio(v mix.Value, args map[string]any) (mix.Value, error) {
	start, err := argumentNumber("position", args["position"])
	if err != nil {
		return mix.Value{}, err
	}
	if args["end"] == nil {
		return v.Pan(start, nil)
	}
	end, err := argumentNumber("end", args["end"])
	if err != nil {
		return mix.Value{}, err
	}
	return v.Pan(start, &end)
}

func listArguments(value any) []any {
	if tuple, ok := value.(script.Tuple); ok {
		return []any(tuple)
	}
	return value.([]any)
}

func concatAudio(call *script.Call) (any, error) {
	gap, overlap, err := framesPair(call.Arguments, "gap_ms", "crossfade_ms")
	if err != nil {
		return nil, err
	}
	if gap < 0 || overlap < 0 || gap > 0 && overlap > 0 {
		return nil, fmt.Errorf("gap and crossfade must be nonnegative and only one can be nonzero")
	}
	clips := listArguments(call.Arguments["clips"])
	if _, err := call.ReserveMemory(int64(len(clips)) * 160); err != nil {
		return nil, err
	}
	parts := make([]mix.JoinPart, 0, len(clips))
	for i, raw := range clips {
		object, ok := raw.(*script.Object)
		if !ok || object.Type != "Audio" {
			return nil, fmt.Errorf("clips[%d] must be Audio", i)
		}
		part := mix.JoinPart{Value: object.Data.(audioValue).Value}
		if i != 0 {
			part.Gap, part.Overlap = gap, overlap
		}
		parts = append(parts, part)
	}
	return editedAudio(mix.Concat(parts))
}

func reflectAudio(v mix.Value, args map[string]any) (mix.Value, error) {
	inputs := listArguments(args["taps"])
	if len(inputs) > 12 {
		return mix.Value{}, fmt.Errorf("supply at most 12 reflections")
	}
	taps := make([]mix.Reflection, 0, len(inputs))
	delays := make([]int64, 0, len(inputs))
	exactMS := true
	for _, raw := range inputs {
		fields, ok := raw.(map[string]any)
		if !ok {
			return mix.Value{}, fmt.Errorf("each reflection must be a dictionary")
		}
		for key := range fields {
			switch key {
			case "delay_ms", "gain_db", "pan", "lowpass_hz":
			default:
				return mix.Value{}, fmt.Errorf("unknown reflection field %q", key)
			}
		}
		delay, err := argumentFrames("delay_ms", fields["delay_ms"])
		if err != nil {
			return mix.Value{}, err
		}
		if delay < 1 || delay > 500*framesPerMS {
			return mix.Value{}, fmt.Errorf("reflection delay allowed range is 1 to %d frames", 500*framesPerMS)
		}
		gain, err := argumentNumber("gain_db", fields["gain_db"])
		if err != nil {
			return mix.Value{}, err
		}
		pan, err := argumentNumber("pan", fields["pan"])
		if err != nil {
			return mix.Value{}, err
		}
		var lowpass *float64
		if fields["lowpass_hz"] != nil {
			hz, err := argumentNumber("lowpass_hz", fields["lowpass_hz"])
			if err != nil {
				return mix.Value{}, err
			}
			lowpass = &hz
		}
		delays = append(delays, delay)
		taps = append(taps, mix.Reflection{DelayMS: delay / framesPerMS, GainDB: gain, Pan: pan, LowpassHz: lowpass})
		exactMS = exactMS && delay%framesPerMS == 0
	}
	if exactMS {
		return v.Reflections(taps)
	}
	if v.Frames() == 0 {
		return v, nil
	}
	// Mix accepts placement on the exact frame clock. Use the same mono
	// fold-down, filter, gain and stereo balance as the millisecond returns.
	mono, err := v.Width(0)
	if err != nil {
		return mix.Value{}, err
	}
	returns := make([]mix.PlacedSound, 0, len(taps))
	for i, tap := range taps {
		value := mono
		if tap.LowpassHz != nil {
			value, err = value.Lowpass(*tap.LowpassHz)
			if err != nil {
				return mix.Value{}, err
			}
		}
		returns = append(returns, mix.PlacedSound{
			Value: value, Start: delays[i], GainDB: tap.GainDB, Pan: tap.Pan,
		})
	}
	return mix.Mix(v, returns)
}
