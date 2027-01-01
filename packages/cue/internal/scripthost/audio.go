package scripthost

import (
	"fmt"
	"math"
	"strings"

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
			value, err := project.BuildAudio("silence", map[string]int64{"ms": frames}, nil, nil, nil)
			return audioObject(value), err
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
		"time_map": editTimeMapOperation(),
		"frames": document(memberProperty(func(call *script.Call) (any, error) {
			return call.Receiver.Data.(audioValue).Value.Frames(), nil
		}), "Audio.frames", "Read the exact length on the working clock.", "integer", "Frames at 48 kHz", "report(audio.silence(20).frames)"),
		"duration_ms": document(memberProperty(func(call *script.Call) (any, error) {
			return durationMS(call.Receiver.Data.(audioValue).Value.Frames()), nil
		}), "Audio.duration_ms", "Read the duration rounded up to a whole millisecond.", "integer", "Milliseconds", "report(audio.silence(frames(97)).duration_ms)"),
	}
	endpoints := []script.Parameter{timeParameter("start_ms", false), timeParameter("end_ms", false)}
	overlap := timeParameter("crossfade_ms", true)
	members["clip"] = audioTransform("clip(start_ms, end_ms)", "Keep a half-open interval of audio.", audioUnits, "a.clip(10, 20)", endpoints)
	members["repeat"] = audioTransform("repeat(count, crossfade_ms=0)", "Repeat audio with optional equal-power crossfades.", audioUnits,
		"a.repeat(2, crossfade_ms=5)", []script.Parameter{parameter("count", "int", false), overlap})
	members["remove"] = audioTransform("remove(start_ms, end_ms, crossfade_ms=0)", "Remove an interval and close the gap.", audioUnits,
		"a.remove(20, 40, crossfade_ms=5)", []script.Parameter{endpoints[0], endpoints[1], overlap})
	members["insert"] = audioTransform("insert(at_ms, audio, crossfade_ms=0)", "Insert audio at a frame boundary.", audioUnits,
		"a.insert(50, b, crossfade_ms=5)", []script.Parameter{timeParameter("at_ms", false), parameter("audio", "Audio", false), overlap})
	members["replace"] = audioTransform("replace(start_ms, end_ms, audio, crossfade_ms=0)", "Replace an interval with other audio.", audioUnits,
		"a.replace(20, 40, b, crossfade_ms=5)", []script.Parameter{endpoints[0], endpoints[1], parameter("audio", "Audio", false), overlap})
	members["mix"] = audioTransform("mix(other, at_ms=0)", "Sum another clip at a frame boundary and retain both tails.", audioUnits,
		"a.mix(b, at_ms=15)", []script.Parameter{parameter("other", "Audio", false), timeParameter("at_ms", true)})
	members["fade"] = audioTransform("fade(in_ms=0, out_ms=0)", "Set linear fades at the start and end.", audioUnits,
		"a.fade(in_ms=10, out_ms=10)", []script.Parameter{timeParameter("in_ms", true), timeParameter("out_ms", true)})
	members["envelope"] = audioTransform("envelope(start_ms, end_ms, gain_db, fade_ms=0)", "Set gain in an interval with optional fades.", audioUnits+" and decibels",
		"a.envelope(20, 40, -6, fade_ms=5)", []script.Parameter{endpoints[0], endpoints[1], numberParameter("gain_db", false), timeParameter("fade_ms", true)})
	members["pan"] = audioTransform("pan(position, end=None)", "Balance stereo from left (-1) to right (1), with an optional moving pan.",
		"Stereo balance from -1 to 1", "a.pan(-0.5, end=0.5)", []script.Parameter{numberParameter("position", false), {Name: "end", Types: []string{"int", "float", "NoneType"}, Optional: true}})
	members["reflections"] = audioTransform("reflections(taps)", "Add delayed mono returns with level, pan and optional low-pass.", audioUnits+" with decibels and hertz",
		`a.reflections([{"delay_ms":10, "gain_db":-6, "pan":0, "lowpass_hz":4000}])`, []script.Parameter{{Name: "taps", Types: []string{"list", "tuple"}}})
	for _, setting := range []struct {
		name, argument, description, units, example string
	}{
		{"gain", "db", "Change the audio level.", "Decibels", "a.gain(-3)"},
		{"lowpass", "hz", "Attenuate frequencies above the cutoff.", "Hertz", "a.lowpass(800)"},
		{"highpass", "hz", "Attenuate frequencies below the cutoff.", "Hertz", "a.highpass(120)"},
		{"width", "amount", "Change stereo width, with zero producing mono.", "Stereo width multiplier", "a.width(0.5)"},
	} {
		members[setting.name] = audioTransform(setting.name+"("+setting.argument+")", setting.description, setting.units, setting.example,
			[]script.Parameter{numberParameter(setting.argument, false)})
	}
	return members
}

func audioTransform(signature, description, units, example string, params []script.Parameter) script.Operation {
	return document(authoringMethod(params, false, func(call *script.Call) (any, error) {
		if _, err := call.ReserveMemory(256); err != nil {
			return nil, err
		}
		op, _, _ := strings.Cut(signature, "(")
		inputs := []project.ScriptAudio{call.Receiver.Data.(audioValue).ScriptAudio}
		times := make(map[string]int64)
		numbers := make(map[string]float64)
		var taps []project.RecipeReflection
		for _, param := range params {
			name := param.Name
			arg := call.Arguments[name]
			if arg == nil {
				continue
			}
			var err error
			switch {
			case name == "audio" || name == "other":
				inputs = append(inputs, arg.(*script.Object).Data.(audioValue).ScriptAudio)
			case name == "count":
				count, ok := arg.(int64)
				if !ok {
					return nil, fmt.Errorf("count must fit in a signed 64-bit integer")
				}
				times[name] = count
			case name == "taps":
				taps, err = reflectionArguments(arg)
			case strings.HasSuffix(name, "_ms"):
				times[name], err = argumentFrames(name, arg)
			default:
				numbers[name], err = argumentNumber(name, arg)
			}
			if err != nil {
				return nil, err
			}
		}
		value, err := project.BuildAudio(op, times, numbers, taps, inputs)
		if err != nil {
			return nil, err
		}
		return audioObject(value), nil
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
	inputs := make([]project.ScriptAudio, 0, len(clips))
	for i, raw := range clips {
		object, ok := raw.(*script.Object)
		if !ok || object.Type != "Audio" {
			return nil, fmt.Errorf("clips[%d] must be Audio", i)
		}
		inputs = append(inputs, object.Data.(audioValue).ScriptAudio)
	}
	value, err := project.BuildAudio("concat", map[string]int64{"gap_ms": gap, "crossfade_ms": overlap}, nil, nil, inputs)
	if err != nil {
		return nil, err
	}
	return audioObject(value), nil
}

func reflectionArguments(argument any) ([]project.RecipeReflection, error) {
	inputs := listArguments(argument)
	if len(inputs) > 12 {
		return nil, fmt.Errorf("supply at most 12 reflections")
	}
	taps := make([]project.RecipeReflection, 0, len(inputs))
	for _, raw := range inputs {
		fields, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("each reflection must be a dictionary")
		}
		for key := range fields {
			switch key {
			case "delay_ms", "gain_db", "pan", "lowpass_hz":
			default:
				return nil, fmt.Errorf("unknown reflection field %q", key)
			}
		}
		delay, err := argumentFrames("delay_ms", fields["delay_ms"])
		if err != nil {
			return nil, err
		}
		if delay < 1 || delay > 500*framesPerMS {
			return nil, fmt.Errorf("reflection delay allowed range is 1 to %d frames", 500*framesPerMS)
		}
		gain, err := argumentNumber("gain_db", fields["gain_db"])
		if err != nil {
			return nil, err
		}
		pan, err := argumentNumber("pan", fields["pan"])
		if err != nil {
			return nil, err
		}
		var lowpass *float64
		if fields["lowpass_hz"] != nil {
			hz, err := argumentNumber("lowpass_hz", fields["lowpass_hz"])
			if err != nil {
				return nil, err
			}
			lowpass = &hz
		}
		taps = append(taps, project.RecipeReflection{Delay: delay, Gain: gain, Pan: pan, Lowpass: lowpass})
	}
	return taps, nil
}
