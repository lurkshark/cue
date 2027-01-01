package scripthost

import (
	"fmt"
	"math"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/mix"
	"github.com/lurkshark/cue/packages/script"
)

func (h *host) listenOperation() script.Operation {
	return document(authoringMethod([]script.Parameter{parameter("audio", "Audio", false), parameter("label", "string", true)}, true, h.listen),
		"listen(audio, label=None)", "Return a labeled playback clip in the run's audio results.", "None", audioUnits,
		`listen(audio.silence(100), label="A short pause")`, "PLAYBACK_RANGE", "PLAYBACK_STORE_FAILED")
}

func (h *host) listen(call *script.Call) (any, error) {
	audio := call.Arguments["audio"].(*script.Object).Data.(audioValue).ScriptAudio
	label, _ := call.Arguments["label"].(string)
	frames := audio.Value.Frames()
	if frames > h.limits.AudioFrames {
		return nil, Limit("audio_frames")
	}
	bytes := 4*frames + int64(len(label)) + 256
	if _, err := call.ReserveMemory(bytes); err != nil {
		return nil, err
	}
	if err := h.reserveCaptured(bytes); err != nil {
		return nil, err
	}
	defer h.pauseAudioClock(call)()
	entry, prepared, err := project.PrepareScriptPlayback(h.playbackStore, audio, label, mix.ReadOptions{
		BeforeDecode: func(frames int64) error {
			h.audioWork.DecodedFrames += frames
			return call.Check()
		},
	})
	if err != nil {
		return nil, err
	}
	h.audioEntries = append(h.audioEntries, entry)
	h.preparedAudio = append(h.preparedAudio, prepared)
	return nil, nil
}

func (h *host) reviewType() script.ObjectType {
	return script.ObjectType{Members: map[string]script.Operation{
		"reel": document(authoringMethod([]script.Parameter{
			{Name: "clips", Types: []string{"list", "tuple"}}, {Name: "labels", Types: []string{"list", "tuple"}},
		}, false, h.reviewReel), "review.reel(clips, labels)", "Place labeled clips in order with 180 milliseconds of silence between them.",
			"Audio", audioUnits, `listen(review.reel([audio.silence(80), audio.silence(120)], labels=["First", "Second"]), label="Pauses")`, "PLAYBACK_RANGE"),
		"compare": document(authoringMethod([]script.Parameter{
			parameter("before", "Audio", false), parameter("after", "Audio", false), timeParameter("start_ms", false),
			timeParameter("end_ms", false), parameter("match_levels", "bool", true),
		}, false, h.reviewCompare), "review.compare(before, after, start_ms, end_ms, match_levels=False)",
			"Compare the same passage in two audio values with optional peak matching.", "Audio", audioUnits,
			`a = audio.silence(100)
listen(review.compare(a, a, start_ms=20, end_ms=40), label="Compare pauses")`, "PLAYBACK_RANGE"),
	}}
}

func (h *host) reviewReel(call *script.Call) (any, error) {
	clips := listArguments(call.Arguments["clips"])
	labels := listArguments(call.Arguments["labels"])
	if len(clips) != len(labels) {
		return nil, fmt.Errorf("supply one label for each clip")
	}
	if _, err := call.ReserveMemory(int64(len(clips)) * 320); err != nil {
		return nil, err
	}
	values := make([]project.ScriptAudio, 0, len(clips))
	names := make([]string, 0, len(clips))
	for i, clip := range clips {
		object, ok := clip.(*script.Object)
		if !ok || object.Type != "Audio" {
			return nil, fmt.Errorf("clips[%d] must be Audio", i)
		}
		name, ok := labels[i].(string)
		if !ok {
			return nil, fmt.Errorf("labels[%d] must be a string", i)
		}
		values = append(values, object.Data.(audioValue).ScriptAudio)
		names = append(names, name)
	}
	reel, err := project.MakePlaybackReel(values, names, nil)
	if err != nil {
		return nil, err
	}
	return audioObject(reel), nil
}

func (h *host) reviewCompare(call *script.Call) (any, error) {
	start, end, err := framesPair(call.Arguments, "start_ms", "end_ms")
	if err != nil {
		return nil, err
	}
	match, _ := call.Arguments["match_levels"].(bool)
	var gains []*float64
	clips := make([]project.ScriptAudio, 0, 2)
	for _, arg := range []string{"before", "after"} {
		audio := call.Arguments[arg].(*script.Object).Data.(audioValue).ScriptAudio
		value, err := audio.Value.Clip(start, end)
		if err != nil {
			return nil, err
		}
		clips = append(clips, audio.ClipForPlayback(value, start, end))
	}
	if match {
		if end-start > h.limits.AudioFrames {
			return nil, Limit("audio_frames")
		}
		defer h.pauseAudioClock(call)()
		gains = make([]*float64, 0, len(clips))
		for _, clip := range clips {
			stats, err := mix.Measure(clip.Value, nil, mix.WorkOptions{Context: call.Context})
			if err != nil {
				return nil, err
			}
			var gain float64
			if stats[0].SamplePeak > 0 {
				gain = -6 - 20*math.Log10(stats[0].SamplePeak)
			}
			gains = append(gains, &gain)
		}
	}
	reel, err := project.MakePlaybackReel(clips, []string{"Before", "After"}, gains)
	if err != nil {
		return nil, err
	}
	return audioObject(reel), nil
}

func (h *host) bindListeningProject(members map[string]script.Operation) {
	members["reports"] = document(memberProperty(func(*script.Call) (any, error) {
		reports, err := h.view.ListeningReports()
		if err != nil {
			return nil, err
		}
		return jsonScriptValue(reports)
	}), "project.reports", "Read the agent's heard reports and withdrawals in order.", "list of reports",
		"Milliseconds and source frames", "report(project.reports)")
	members["status"] = document(script.Operation{Invoke: func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(projectView)
		coverage, err := h.changeRun.ListeningCoverage("", view.base)
		if err != nil {
			return nil, err
		}
		return jsonScriptValue(map[string]any{"listening": coverage})
	}}, "project.status()", "Read listening coverage for the project's recordings.", "dictionary", "Source frames", "report(project.status())")
}

func sceneListening() script.Operation {
	return authoringProperty("scene.listening", "Read listening coverage for the scene's recordings.",
		"list of recording coverage", "Source frames", "report(scene.listening)", func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(sceneView)
			coverage, err := view.run.ListeningCoverage(view.id, view.base)
			if err != nil {
				return nil, err
			}
			return jsonScriptValue(coverage)
		})
}
