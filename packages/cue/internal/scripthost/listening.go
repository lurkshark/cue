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
	return nil, h.listenAudio(call, audio, label, "")
}

func (h *host) listenAudio(call *script.Call, audio project.ScriptAudio, label, candidate string) error {
	frames := audio.Value.Frames()
	if frames > h.limits.AudioFrames-h.returnedAudio {
		return audioFrameLimit(audio)
	}
	bytes := 4*frames + int64(len(label)) + 256
	if _, err := call.ReserveMemory(bytes); err != nil {
		if audio.ProgramMaster {
			return &MasteringLimit{err}
		}
		return err
	}
	if err := h.reserveCaptured(bytes); err != nil {
		if audio.ProgramMaster {
			return &MasteringLimit{err}
		}
		return err
	}
	defer h.pauseAudioClock(call)()
	entry, prepared, err := project.PrepareScriptPlayback(h.playbackStore, audio, label, h.audioReadOptions(call, audio))
	if err != nil {
		return err
	}
	h.returnedAudio += frames
	if candidate == "" {
		h.audioEntries = append(h.audioEntries, entry)
	} else {
		prepared.BindCandidate(candidate)
	}
	h.preparedAudio = append(h.preparedAudio, prepared)
	return nil
}

func (h *host) reviewType() script.ObjectType {
	members := map[string]script.Operation{
		"reel": document(authoringMethod([]script.Parameter{
			{Name: "clips", Types: []string{"list", "tuple"}}, {Name: "labels", Types: []string{"list", "tuple"}},
		}, false, h.reviewReel), "review.reel(clips, labels)", "Place labeled clips in order with 180 milliseconds of silence between them.",
			"Audio", audioUnits, `listen(review.reel([audio.silence(80), audio.silence(120)], labels=["First", "Second"]), label="Pauses")`, "PLAYBACK_RANGE"),
		"compare": document(authoringMethod([]script.Parameter{
			parameter("before", "Audio", false), parameter("after", "Audio", false), timeParameter("start_ms", true),
			timeParameter("end_ms", true), parameter("match_levels", "bool", true), parameter("around", "string", true),
		}, false, h.reviewCompare), "review.compare(before, after, start_ms=None, end_ms=None, match_levels=False, around=None)",
			"Compare two audio passages by range or around the same placement in each mix, with optional peak matching.", "Audio", audioUnits,
			`a = audio.silence(100)
listen(review.compare(a, a, start_ms=20, end_ms=40), label="Compare pauses")`, "PLAYBACK_RANGE"),
	}
	members["analyze"] = document(authoringMethod([]script.Parameter{
		parameter("audio", "Audio", false), timeParameter("start_ms", true), timeParameter("end_ms", true),
	}, false, h.reviewAnalyze), "review.analyze(audio, start_ms=None, end_ms=None)",
		"Measure levels, quiet spans, tones and attacks on the supplied audio's clock.", "dictionary", audioUnits,
		`report(review.analyze(audio.silence(100)))`)
	members["windows"] = document(authoringMethod([]script.Parameter{
		parameter("audio", "Audio", false), parameter("focus", "string", false),
	}, false, h.reviewWindows), "review.windows(audio, focus)", "Find playable windows around endings, attacks, tones or quiet spans.",
		"list of window dictionaries", audioUnits, `report(review.windows(audio.silence(100), focus="quiet"))`)
	members["find"] = document(authoringMethod([]script.Parameter{
		parameter("sample", "Audio", false), parameter("audio", "Audio", false),
	}, false, h.reviewFind), "review.find(sample, audio)", "Rank passages that resemble an audible sample and flag weak matches.",
		"list of match dictionaries", audioUnits, requiring(`a = files["recording"].audio
report(review.find(a.clip(0, 50), a))`, namedAudioRequired+" Use at least 50 milliseconds of audible audio."))
	h.bindPassageReview(members)
	members["joins"] = reviewJoinsOperation()
	members["occurrences"] = h.programOccurrences()
	return script.ObjectType{Members: members}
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
	around, aroundPlacement := call.Arguments["around"].(string)
	var start, end int64
	if aroundPlacement {
		if call.Arguments["start_ms"] != nil || call.Arguments["end_ms"] != nil {
			return nil, fmt.Errorf("supply around or both start_ms and end_ms")
		}
	} else {
		if call.Arguments["start_ms"] == nil || call.Arguments["end_ms"] == nil {
			return nil, fmt.Errorf("supply both start_ms and end_ms")
		}
		var err error
		start, end, err = framesPair(call.Arguments, "start_ms", "end_ms")
		if err != nil {
			return nil, err
		}
	}
	match, _ := call.Arguments["match_levels"].(bool)
	var gains []*float64
	clips := make([]project.ScriptAudio, 0, 2)
	for _, arg := range []string{"before", "after"} {
		audio := call.Arguments[arg].(*script.Object).Data.(audioValue).ScriptAudio
		if aroundPlacement {
			position, found := audio.PlacementPositions[around]
			if !found {
				return nil, fmt.Errorf("placement %q must be in both rendered mixes. Supply start_ms and end_ms", around)
			}
			const margin = 500 * framesPerMS
			start, end = max(0, position.StartFrame-margin), min(audio.Value.Frames(), position.EndFrame+margin)
		}
		value, err := audio.Value.Clip(start, end)
		if err != nil {
			return nil, err
		}
		clips = append(clips, audio.ClipForPlayback(value, start, end))
	}
	if match {
		defer h.pauseAudioClock(call)()
		gains = make([]*float64, 0, len(clips))
		for _, clip := range clips {
			options := h.audioReadOptions(call, clip)
			value, err := clip.ValueForRead(0, clip.Value.Frames(), options)
			if err != nil {
				return nil, err
			}
			stats, err := mix.Measure(value, nil, mix.WorkOptions{Context: call.Context, ReadOptions: options})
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
		defer h.pauseAudioClock(call)()
		coverage, err := h.changeRun.ListeningCoverage("", view.base, h.audioReadOptions(call, project.ScriptAudio{}))
		if err != nil {
			return nil, err
		}
		p, err := h.changeRun.Program(view.base)
		if err != nil {
			return nil, err
		}
		if len(p.Scenes) > 0 || p.Frames > 0 {
			program, err := h.changeRun.ProgramListening(p, view.base, h.audioReadOptions(call, project.ScriptAudio{}))
			if err != nil {
				return nil, err
			}
			coverage = append(coverage, program)
		}
		return jsonScriptValue(map[string]any{"listening": coverage})
	}}, "project.status()", "Read listening coverage for the project's recordings.", "dictionary", "Source frames", "report(project.status())")
}

func (h *host) sceneListening() script.Operation {
	return authoringProperty("scene.listening", "Read listening coverage for the scene's recordings.",
		"list of recording coverage", "Source frames", "report(scene.listening)", func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(sceneView)
			defer h.pauseAudioClock(call)()
			audio := project.ScriptAudio{Playback: project.PlaybackSource{Stage: project.MixReviewStage, Scene: project.ScenePrefix + view.id}}
			coverage, err := view.run.ListeningCoverage(view.id, view.base, h.audioReadOptions(call, audio))
			if err != nil {
				return nil, err
			}
			return jsonScriptValue(coverage)
		})
}
