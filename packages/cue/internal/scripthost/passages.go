package scripthost

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/mix"
	"github.com/lurkshark/cue/packages/script"
)

type transcriptView struct {
	current project.ScriptTranscript
	history []project.ScriptTranscript
}

func (v transcriptView) result() (any, error) { return jsonScriptValue(v.current) }

func (h *host) transcriptType() script.ObjectType {
	members := map[string]script.Operation{
		"history": assetProperty("transcript", "history", "Read earlier transcripts on this take in attachment order.",
			"list of transcript dictionaries", "Milliseconds", `report(project.take("first").transcript.history)`,
			savedTakeRequired+" Attach two different transcripts to the take.", func(call *script.Call) (any, error) {
				return jsonScriptValue(call.Receiver.Data.(transcriptView).history)
			}),
	}
	for _, property := range []struct{ name, detail, returns string }{
		{"take", "Read the exact take reference.", "string"},
		{"words", "Read timed transcript words in order.", "list of word dictionaries"},
		{"matches", "Read the scripted lines and their estimated positions.", "list of line dictionaries"},
		{"differences", "Read the estimated substitutions, omissions and additions.", "list of difference dictionaries"},
	} {
		members[property.name] = assetProperty("transcript", property.name, property.detail, property.returns, "Source milliseconds",
			`report(project.take("first").transcript.`+property.name+`)`, savedTakeRequired+" Attach a transcript to the take.",
			func(call *script.Call) (any, error) {
				value, err := call.Receiver.Data.(transcriptView).result()
				if err != nil {
					return nil, err
				}
				return value.(map[string]any)[property.name], nil
			})
	}
	return withSummary(members, "transcript", requiring(
		`report(project.take("first").transcript.summary())`, savedTakeRequired+" Attach a transcript to the take."))
}

func (h *host) bindTakeEvidence(members map[string]script.Operation) {
	members["set_mark"] = document(authoringMethod([]script.Parameter{
		parameter("name", "string", false), parameter("start_ms", "int", false), parameter("end_ms", "int", true),
	}, true, h.setMark), "take.set_mark(name, start_ms, end_ms=None)", "Stage confirmed timing on this exact take.",
		"mark dictionary", "Source milliseconds", requiring(`project.take("first").set_mark("knock", start_ms=20)`, savedTakeRequired),
		"INVALID_MARK", "STALE_AUDIO_SOURCE")
	members["marks"] = assetProperty("take", "marks", "Read the marks on this take.", "list of mark dictionaries", "Source milliseconds",
		`report(project.take("first").marks)`, savedTakeRequired, func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(takeView)
			marks, err := h.changeRun.Marks(view.take, view.base)
			if err != nil {
				return nil, err
			}
			values := make([]any, 0, len(marks))
			for _, mark := range marks {
				values = append(values, markResult(mark))
			}
			return values, nil
		})
	members["marker"] = document(stringMethod("name", false, func(call *script.Call) (any, error) {
		view := call.Receiver.Data.(takeView)
		marks, err := h.changeRun.Marks(view.take, view.base)
		if err != nil {
			return nil, err
		}
		for _, mark := range marks {
			if mark.Name == call.Arguments["name"] {
				return markResult(mark), nil
			}
		}
		return nil, nil
	}), "take.marker(name)", "Read the named mark on this take.", "mark dictionary or None", "Source milliseconds",
		requiring(`report(project.take("first").marker("knock"))`, savedTakeRequired))
	members["set_transcript"] = document(authoringMethod([]script.Parameter{parameter("data", "dict", false)}, true,
		func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(takeView)
			if view.base {
				return nil, errReadOnlyView
			}
			data, err := json.Marshal(call.Arguments["data"])
			if err != nil {
				return nil, err
			}
			return nil, h.changeRun.SetTranscript(view.take, data)
		}), "take.set_transcript(data)", "Stage timed transcript segments and retain the current scene script for comparison.",
		"None", "Source milliseconds", requiring(`project.take("first").set_transcript({"segments": [{"start_ms": 5, "end_ms": 40, "text": "Hello."}]})`,
			savedTakeRequired+" Use a performance take at least 40 milliseconds long."), "INVALID_TRANSCRIPT", "TRANSCRIPT_RANGE", "STALE_AUDIO_SOURCE")
	members["transcript"] = assetProperty("take", "transcript", "Read timed words, aligned lines and differences for this take.",
		"transcript or None", "Source milliseconds", `report(project.take("first").transcript)`, savedTakeRequired,
		func(call *script.Call) (any, error) {
			view := call.Receiver.Data.(takeView)
			records, err := h.changeRun.TakeTranscripts(view.take, view.base)
			if err != nil || len(records) == 0 {
				return nil, err
			}
			return &script.Object{Type: "transcript", Data: transcriptView{current: records[len(records)-1], history: records[:len(records)-1]}}, nil
		})
}

func markResult(mark project.TakeMark) map[string]any {
	return map[string]any{"take": mark.Take, "name": mark.Name, "start_ms": mark.StartMS, "end_ms": mark.EndMS}
}

func (h *host) setMark(call *script.Call) (any, error) {
	view := call.Receiver.Data.(takeView)
	if view.base {
		return nil, errReadOnlyView
	}
	name := call.Arguments["name"].(string)
	start, err := integerArg(call, "start_ms", name, 0)
	if err != nil {
		return nil, err
	}
	end, err := integerArg(call, "end_ms", name, start)
	if err != nil {
		return nil, err
	}
	mark, err := h.changeRun.SetMark(view.take, name, start, end)
	if err != nil {
		return nil, err
	}
	return markResult(mark), nil
}

func (h *host) bindPassageReview(members map[string]script.Operation) {
	members["gap"] = document(authoringMethod([]script.Parameter{
		{Name: "scene", Types: []string{"scene", "string"}},
		parameter("effect", "string", false), parameter("line", "string", false),
	}, false, h.reviewGap), "review.gap(scene, effect, line)", "Compare the planned and evidenced distances from a sound to a spoken line.",
		"dictionary", "Signed milliseconds", requiring(`report(review.gap(project.scene("01"), "bell", "opening"))`,
			"Use scene 01 with a sound cue bell and a dialogue cue opening."), "NO_PROJECT", "TIMING_CUE", "STALE_AUDIO_SOURCE")
	at := script.Parameter{Name: "at", Types: []string{"list", "tuple", "string"}, Optional: true}
	members["term"] = document(authoringMethod([]script.Parameter{parameter("term", "string", false), at}, false, h.reviewTerm),
		"review.term(term, at=None)", "Find every scripted use and include playable timing where available. Supply at as scene, line, start and end rows.",
		"dictionary with matches", "Source milliseconds", requiring(`report(review.term("lantern"))`, "Use a project with scenes."),
		"NO_PROJECT", "INVALID_TERM", "COMPARISON_RANGE", "STALE_AUDIO_SOURCE")
	members["voice"] = document(authoringMethod([]script.Parameter{{Name: "voice", Types: []string{"voice", "string"}}, at}, false, h.reviewVoice),
		"review.voice(voice, at=None)", "List listening samples first, then one selected performance excerpt per scene or the supplied scene, line, start and end rows.",
		"dictionary with excerpts and skipped scenes", "Source milliseconds", requiring(`report(review.voice("keeper"))`, "Use a project with voice keeper."),
		"NO_PROJECT", "VOICE_NOT_FOUND", "COMPARISON_RANGE", "STALE_AUDIO_SOURCE")
}

func (h *host) reviewGap(call *script.Call) (any, error) {
	if h.changeRun == nil {
		return nil, ErrNoProject
	}
	var id string
	var base bool
	switch scene := call.Arguments["scene"].(type) {
	case *script.Object:
		view := scene.Data.(sceneView)
		id, base = view.id, view.base
	case string:
		id = scene
	}
	gap, take, err := h.changeRun.ReviewGap(id, call.Arguments["effect"].(string), call.Arguments["line"].(string), base)
	if err != nil {
		return nil, err
	}
	if take.Ref != "" && !gap.Edited && gap.Effect.StartMS == nil && gap.Effect.PlannedStartMS != nil {
		if err := h.estimateAttack(call, take, base, &gap.Effect); err != nil {
			return nil, err
		}
		gap.SetActual()
	}
	return jsonScriptValue(gap)
}

func (h *host) estimateAttack(call *script.Call, take project.Take, base bool, effect *project.TimingPosition) error {
	const radius, baseline = 1000, 40
	planned := *effect.PlannedStartMS
	if planned < 0 || planned >= take.DurationMS && planned-take.DurationMS >= radius {
		return nil
	}
	audio, err := h.changeRun.TakeAudio(call.Context, take, base)
	if err != nil {
		return audioReadError(call, audio, err)
	}
	last := audio.Value.Frames()
	start := min(last, max(0, planned-radius-baseline)*framesPerMS)
	end := last
	if planned <= take.DurationMS-radius-baseline {
		end = min(end, (planned+radius+baseline)*framesPerMS)
	}
	if start >= end {
		return nil
	}
	signal, err := mix.Analyze(audio.Value, &mix.FrameInterval{Start: start, End: end}, h.audioReadOptions(call, audio))
	if err != nil {
		return audioReadError(call, audio, err)
	}
	bestDistance := int64(radius + 1)
	for _, attack := range signal.Attacks {
		position := attack.Frame / framesPerMS
		if distance := max(position-planned, planned-position); distance < bestDistance {
			effect.StartMS, effect.Timing = &position, project.TimingEstimated
			bestDistance = distance
		}
	}
	return nil
}

func passageSelectors(value any) ([]project.ComparisonSelector, error) {
	if text, ok := value.(string); ok {
		decoded, err := jsonScriptValue(json.RawMessage(text))
		if err != nil {
			return nil, fmt.Errorf("at must be a JSON list of ranges: %w", err)
		}
		value = decoded
	}
	if value == nil {
		return nil, nil
	}
	var rows []any
	switch items := value.(type) {
	case []any:
		rows = items
	case script.Tuple:
		rows = items
	default:
		return nil, fmt.Errorf("at must be a list of ranges")
	}
	selectors := make([]project.ComparisonSelector, 0, len(rows))
	for i, raw := range rows {
		var row []any
		switch item := raw.(type) {
		case []any:
			row = item
		case script.Tuple:
			row = item
		}
		if len(row) != 4 {
			return nil, invalidPassageSelector(i)
		}
		scene, validScene := row[0].(string)
		cue, validCue := row[1].(string)
		start, validStart := row[2].(int64)
		end, validEnd := row[3].(int64)
		if !validScene || !validCue || !validStart || !validEnd || scene == "" || cue == "" {
			return nil, invalidPassageSelector(i)
		}
		selectors = append(selectors, project.ComparisonSelector{
			ComparisonLine: project.ComparisonLine{Scene: project.ScenePrefix + strings.TrimPrefix(scene, project.ScenePrefix), Cue: cue},
			StartMS:        start, EndMS: end,
		})
	}
	return selectors, nil
}

func invalidPassageSelector(index int) error {
	return fmt.Errorf("at[%d] must contain a scene ID, a line ID, and two whole-millisecond bounds", index)
}

func (h *host) reviewTerm(call *script.Call) (any, error) {
	if h.changeRun == nil {
		return nil, ErrNoProject
	}
	term := call.Arguments["term"].(string)
	selectors, err := passageSelectors(call.Arguments["at"])
	if err != nil {
		return nil, err
	}
	matches, err := h.changeRun.ReviewTerm(term, selectors, false)
	if err != nil {
		return nil, err
	}
	items, err := h.playablePassages(call, matches, false)
	return map[string]any{"term": term, "matches": items}, err
}

func (h *host) reviewVoice(call *script.Call) (any, error) {
	if h.changeRun == nil {
		return nil, ErrNoProject
	}
	var id string
	var base bool
	switch voice := call.Arguments["voice"].(type) {
	case *script.Object:
		view := voice.Data.(voiceView)
		id, base = view.id, view.base
	case string:
		id = strings.TrimPrefix(voice, project.VoicePrefix)
	}
	selectors, err := passageSelectors(call.Arguments["at"])
	if err != nil {
		return nil, err
	}
	excerpts, skipped, err := h.changeRun.ReviewVoice(id, selectors, base)
	if err != nil {
		return nil, err
	}
	items, err := h.playablePassages(call, excerpts, base)
	if err != nil {
		return nil, err
	}
	samples, err := h.changeRun.VoiceSamples(id, base)
	if err != nil {
		return nil, err
	}
	playable := make([]any, 0, len(samples)+len(items))
	for _, sample := range samples {
		if _, err := call.ReserveMemory(int64(len(sample.Label)) + 384); err != nil {
			return nil, err
		}
		if err := call.Check(); err != nil {
			return nil, err
		}
		audio, err := h.changeRun.VoiceSampleAudio(call.Context, id, sample, base)
		if errors.Is(err, project.ErrStaleAudio) {
			skipped = append(skipped, project.ComparisonSkip{Reason: "Listening sample unavailable: " + sample.Label})
			continue
		}
		if err != nil {
			return nil, err
		}
		playable = append(playable, map[string]any{"kind": "sample", "label": sample.Label, "audio": audioObject(audio)})
	}
	for _, item := range items {
		fields := item.(map[string]any)
		if fields["audio"] == nil {
			skipped = append(skipped, project.ComparisonSkip{Scene: fields["scene"].(string), Reason: fields["reason"].(string)})
		} else {
			playable = append(playable, item)
		}
	}
	skipResult, err := jsonScriptValue(skipped)
	return map[string]any{"voice": id, "excerpts": playable, "skipped": skipResult}, err
}

func (h *host) playablePassages(call *script.Call, passages []project.ScriptPassage, base bool) ([]any, error) {
	items := make([]any, 0, len(passages))
	type passageSource struct {
		audio project.ScriptAudio
		err   error
	}
	sources := make(map[string]passageSource)
	for _, passage := range passages {
		item, err := jsonScriptValue(passage)
		if err != nil {
			return nil, err
		}
		fields := item.(map[string]any)
		fields["audio"] = nil
		items = append(items, fields)
		if passage.TranscriptRange == nil {
			continue
		}
		key := passage.Take.Ref
		if passage.Edited {
			key = passage.Scene
		}
		source, ok := sources[key]
		if !ok {
			if passage.Edited {
				source.audio, source.err = h.changeRun.SceneEditAudio(call.Context, strings.TrimPrefix(passage.Scene, project.ScenePrefix), "", base)
			} else {
				source.audio, source.err = h.changeRun.TakeAudio(call.Context, passage.Take, base)
			}
			sources[key] = source
		}
		fields["take"] = passage.Take.Ref
		if errors.Is(source.err, project.ErrStaleAudio) {
			fields["reason"] = "The selected performance audio is unavailable or damaged."
			continue
		}
		if source.err != nil {
			return nil, source.err
		}
		clip, err := editedPassageClip(source.audio, passage)
		if err != nil {
			return nil, err
		}
		fields["audio"], fields["stage"] = clip, source.audio.Playback.Stage
	}
	return items, nil
}

func editedPassageClip(audio project.ScriptAudio, passage project.ScriptPassage) (any, error) {
	parts := passage.EditedFrames
	if len(parts) == 0 {
		return passageClip(audio, passage.StartMS*framesPerMS, min(audio.Value.Frames(), passage.EndMS*framesPerMS))
	}
	if len(parts) == 1 {
		return passageClip(audio, parts[0].StartFrame, parts[0].EndFrame)
	}
	clips := make([]project.ScriptAudio, 0, len(parts))
	labels := make([]string, 0, len(parts))
	for i, part := range parts {
		value, err := audio.Value.Clip(part.StartFrame, part.EndFrame)
		if err != nil {
			return nil, err
		}
		clips = append(clips, audio.ClipForPlayback(value, part.StartFrame, part.EndFrame))
		labels = append(labels, fmt.Sprintf("Part %d", i+1))
	}
	reel, err := project.MakePlaybackReel(clips, labels, nil)
	if err != nil {
		return nil, err
	}
	return audioObject(reel), nil
}
