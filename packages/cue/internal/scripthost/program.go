package scripthost

import (
	"fmt"
	"strings"

	"github.com/lurkshark/cue/packages/cue/internal/project"
	"github.com/lurkshark/cue/packages/script"
)

type programView struct {
	run      *project.ChangeRun
	base     bool
	snapshot *project.ScriptProgram
}

func (v programView) state() (project.ScriptProgram, error) {
	if v.snapshot != nil {
		return *v.snapshot, nil
	}
	return v.run.Program(v.base)
}

func (v programView) result() (any, error) {
	p, err := v.state()
	if err != nil {
		return nil, err
	}
	return map[string]any{"ref": "program", "revision": p.Revision, "frames": p.Frames, "duration_ms": durationMS(p.Frames), "scene_count": len(p.Scenes), "placement_count": len(p.Placements), "delivery": deliverySettings(p)}, nil
}

func programObject(v programView) *script.Object {
	key := "program"
	if v.snapshot != nil {
		key += ":" + v.snapshot.Revision
	} else if v.base {
		key += ":base"
	}
	return &script.Object{Type: "program", Key: key, Data: v}
}

const programExample = "program = project.program\n"

func (h *host) bindProgram(members map[string]script.Operation, types map[string]script.ObjectType) {
	members["program"] = document(memberProperty(func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(projectView)
		return programObject(programView{run: v.run, base: v.base}), nil
	}), "project.program", "Access the ordered scene arrangement.", "program", unitless, "report(project.program)")
	p := map[string]script.Operation{
		"set_order": programEdit("set_order", []script.Parameter{{Name: "ids", Types: []string{"list", "tuple"}}}, "ids", "Set the playback order of all active scenes.", `program.set_order([s.id for s in project.scenes])`, func(v programView, call *script.Call) (any, error) {
			ids := []string{}
			for _, arg := range listArguments(call.Arguments["ids"]) {
				id, err := programSceneArgument(arg)
				if err != nil {
					return nil, err
				}
				ids = append(ids, id)
			}
			return nil, v.run.SetProgramOrder(ids, issueArgument(call))
		}),
		"set_gap": programEdit("set_gap", []script.Parameter{programSceneParameter("before", false), timeParameter("ms", false)}, "before, ms", "Set the gap before a scene, including an explicit zero.", `program.set_gap(before="01", ms=50)`, func(v programView, call *script.Call) (any, error) {
			id, err := programSceneArgument(call.Arguments["before"])
			if err != nil {
				return nil, err
			}
			ms, err := integerArg(call, "ms", id, 0)
			if err != nil {
				return nil, err
			}
			return nil, v.run.SetProgramGap(id, ms, issueArgument(call))
		}),
		"set_default_gap": programEdit("set_default_gap", []script.Parameter{timeParameter("ms", false)}, "ms", "Set the gap between scenes without an explicit join.", `program.set_default_gap(100)`, func(v programView, call *script.Call) (any, error) {
			ms, err := integerArg(call, "ms", "program", 0)
			if err != nil {
				return nil, err
			}
			return nil, v.run.SetProgramGap("", ms, issueArgument(call))
		}),
		"overlap":    programEdit("overlap", []script.Parameter{programSceneParameter("first", false), programSceneParameter("second", false), timeParameter("ms", false)}, "first, second, ms", "Apply an equal-power stereo crossfade between neighboring scenes.", `program.overlap("01", "02", ms=50)`, programJoin(false)),
		"clear_join": programEdit("clear_join", []script.Parameter{programSceneParameter("first", false), programSceneParameter("second", false)}, "first, second", "Clear the stored overlap or the explicit gap before the second scene, even after moving or retiring a scene.", `program.clear_join("01", "02")`, programJoin(true)),
		"restore": programEdit("restore", []script.Parameter{programSceneParameter("scene", false), parameter("revision", "string", false)}, "scene, revision", "Restore a scene's saved gap, joins and anchored placements.", `program.restore("01", program.history()[0].revision)`, func(v programView, call *script.Call) (any, error) {
			id, err := programSceneArgument(call.Arguments["scene"])
			if err != nil {
				return nil, err
			}
			return nil, v.run.RestoreProgramScene(id, call.Arguments["revision"].(string), issueArgument(call))
		}),
	}
	p["render"] = document(authoringMethod(nil, false, func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(programView)
		p, err := v.state()
		if err != nil {
			return nil, err
		}
		audio, err := v.run.RenderProgram(call.Context, p, v.base)
		if err != nil {
			return nil, err
		}
		return audioObject(audio), nil
	}), "program.render()", "Describe the current or saved program audio.", "Audio", audioUnits, requiring(programExample+`listen(program.render().clip(0, 50))`, mixSetup))
	p["master"] = document(authoringMethod(nil, false, h.programMaster), "program.master()", "Master the program using its saved delivery settings. Use cue render program for work beyond the script limits.", "Audio", audioUnits,
		requiring(programExample+`listen(program.master())`, mixSetup), "LIMIT_EXCEEDED", "LOUDNESS_UNREACHABLE", "PEAK_LIMIT")
	p["set_delivery"] = programDeliveryOperation()
	p["delivery"] = document(memberProperty(func(call *script.Call) (any, error) {
		program, err := call.Receiver.Data.(programView).state()
		return deliverySettings(program), err
	}), "program.delivery", "Read the delivery settings used by check, render and master.", "dictionary", "dBFS, LUFS and dBTP", programExample+"report(program.delivery)")
	p["scene"] = document(authoringMethod([]script.Parameter{programSceneParameter("id", false)}, false, func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(programView)
		id, err := programSceneArgument(call.Arguments["id"])
		if err != nil {
			return nil, err
		}
		p, err := v.state()
		if err != nil {
			return nil, err
		}
		s, err := p.Scene(id)
		if err != nil {
			return nil, err
		}
		fields := record(passageRange(s.StartFrame, s.EndFrame))
		fields["id"], fields["title"], fields["ref"] = s.ID, s.Title, project.ScenePrefix+s.ID
		return recordObject("program.scene", project.ScenePrefix+s.ID, p.Revision, fields), nil
	}), "program.scene(id)", "Read a scene's range on the program clock.", "program.scene", audioUnits, requiring(programExample+`report(program.scene("01"))`, mixSetup))
	p["history"] = document(authoringMethod(nil, false, func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(programView)
		history, err := v.run.ProgramHistory()
		if err != nil {
			return nil, err
		}
		rows := make([]any, 0, len(history))
		for _, row := range history {
			rows = append(rows, recordObject("program.version", row.Revision, row.Revision, record{"revision": row.Revision, "reason": row.Reason, "changed_scenes": scriptStrings(row.ChangedScenes)}))
		}
		return rows, nil
	}), "program.history()", "List committed arrangements with their reasons and changed scenes.", "list of program.version", unitless, programExample+"report(program.history())")
	p["at"] = document(stringMethod("revision", false, func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(programView)
		p, err := v.run.ProgramAt(call.Arguments["revision"].(string))
		if err != nil {
			return nil, err
		}
		return programObject(programView{run: v.run, base: true, snapshot: &p}), nil
	}), "program.at(revision)", "Open a historical program by its committed revision.", "program", unitless, requiring(programExample+`report(program.at(program.history()[0].revision))`, "Commit a program arrangement first."))
	p["listening"] = document(memberProperty(func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(programView)
		p, err := v.state()
		if err != nil {
			return nil, err
		}
		coverage, err := v.run.ProgramListening(p, v.base, h.audioReadOptions(call, project.ScriptAudio{}))
		if err != nil {
			return nil, err
		}
		return jsonScriptValue(coverage)
	}), "program.listening", "Summarize listening coverage on the program clock.", "listening coverage", audioUnits, programExample+"report(program.listening)")
	p["placement"] = document(stringMethod("id", false, func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(programView)
		id := call.Arguments["id"].(string)
		p, err := v.state()
		if err != nil {
			return nil, err
		}
		if _, err := p.Placement(id); err != nil {
			return nil, err
		}
		return programPlacementObject(v, id), nil
	}), "program.placement(id)", "Look up a placement by its program ID.", "program.placement", unitless, requiring(programExample+`report(program.placement("bell"))`, programPlacementSetup))
	p["placements"] = document(memberProperty(func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(programView)
		p, err := v.state()
		if err != nil {
			return nil, err
		}
		items := make([]any, 0, len(p.Placements))
		for _, item := range p.Placements {
			items = append(items, programPlacementObject(v, item.ID))
		}
		return items, nil
	}), "program.placements", "List program placements and their timing status.", "list of program.placement", unitless, programExample+"report(program.placements)")
	placeParams := append([]script.Parameter{parameter("audio", "Audio", false), parameter("id", "string", false)}, programPositionParams()...)
	p["place"] = programEdit("place", append(placeParams, programTreatmentParams()...),
		"audio, id, at_ms=None, after=None, before=None, offset_ms=0, gain_db=0, pan=0, fade_in_ms=0, fade_out_ms=0, replace_ms=0, until=None, crossfade_ms=0, duck_db=0, normalize_peak=None, at=None",
		"Place retained audio on the program clock. Repeat to a program time or its last chapter and duck under program dialogue.", `program.place(project.sound("bell").audio, id="bell", at_ms=200)`, func(v programView, call *script.Call) (any, error) {
			id := call.Arguments["id"].(string)
			position, err := programPosition(call, id)
			if err != nil {
				return nil, err
			}
			settings, err := programTreatmentArgs(call, id)
			if err != nil {
				return nil, err
			}
			if err := v.run.ChangeProgramPlacement(id, "add", issueArgument(call), passageAudio(call.Arguments["audio"]), position, settings); err != nil {
				return nil, err
			}
			return programPlacementObject(v, id), nil
		})
	types["program"] = withSummary(p, "program", programExample+"report(program.summary())")
	types["program.scene"] = withSummary(recordMembers("program.scene", []string{"id", "title", "ref", "start_ms", "end_ms", "start_frame", "end_frame"}), "program.scene", requiring(programExample+`report(program.scene("01").summary())`, mixSetup))
	types["program.version"] = withSummary(recordMembers("program.version", []string{"revision", "reason", "changed_scenes"}), "program.version", requiring(programExample+`report(program.history()[0].summary())`, "Commit a program arrangement first."))
	types["program.placement"] = programPlacementType()
	types["occurrence"] = occurrenceType()
}

func deliverySettings(program project.ScriptProgram) map[string]any {
	settings := program.Plan.Delivery
	if settings == nil {
		return map[string]any{}
	}
	if settings.LoudnessLUFS != nil {
		return map[string]any{"loudness": *settings.LoudnessLUFS, "true_peak": *settings.TruePeakDBTP}
	}
	return map[string]any{"gain_db": settings.GainDB, "peak": settings.PeakLimitDBFS}
}

func programDeliveryOperation() script.Operation {
	parameters := []script.Parameter{numberParameter("loudness", true), numberParameter("true_peak", true), numberParameter("gain_db", true), numberParameter("peak", true)}
	return document(authoringMethod(parameters, true, func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(programView)
		if v.base || v.snapshot != nil {
			return nil, errReadOnlyView
		}
		var settings project.MasterProfile
		for i, setting := range []string{"loudness_lufs", "true_peak_dbtp", "gain_db", "peak_limit_dbfs"} {
			arg := parameters[i].Name
			if value := call.Arguments[arg]; value != nil {
				number, err := argumentNumber(arg, value)
				if err != nil {
					return nil, err
				}
				if err := settings.Set(setting, number); err != nil {
					return nil, err
				}
			}
		}
		return nil, v.run.SetProgramDelivery(settings, "")
	}), "program.set_delivery(loudness=None, true_peak=None, gain_db=None, peak=None)", "Set a loudness target from -40 to -5 LUFS with a true peak ceiling from -9 to 0 dBTP, or set gain and a sample peak ceiling of at most 0 dBFS. Call with no settings to restore unity gain.", "None", "dBFS, LUFS and dBTP",
		programExample+"program.set_delivery(loudness=-16, true_peak=-1)", "INVALID_DELIVERY")
}

func (h *host) programMaster(call *script.Call) (any, error) {
	v := call.Receiver.Data.(programView)
	p, err := v.state()
	if err != nil {
		return nil, err
	}
	if p.Frames > h.limits.AudioFrames {
		return nil, &MasteringLimit{Limit("audio_frames")}
	}
	if _, err := call.ReserveMemory(44 + 4*p.Frames); err != nil {
		return nil, &MasteringLimit{err}
	}
	audio, err := v.run.MasterScriptProgram(p, v.base, h.audioReadOptions(call, project.ScriptAudio{ProgramMaster: true}))
	if err != nil {
		return nil, &MasteringLimit{err}
	}
	return audioObject(audio), nil
}

func recordMembers(kind string, names []string) map[string]script.Operation {
	out := make(map[string]script.Operation, len(names))
	for _, name := range names {
		out[name] = memberProperty(func(call *script.Call) (any, error) {
			r, err := call.Receiver.Data.(scriptObject).result()
			if err != nil {
				return nil, err
			}
			return r.(map[string]any)[name], nil
		})
	}
	return out
}

func programEdit(name string, params []script.Parameter, signature, description, example string, invoke func(programView, *script.Call) (any, error)) script.Operation {
	params = append(params, script.Parameter{Name: "issue", Optional: true, Types: []string{"string", "issue"}})
	setup := "Use an existing project."
	switch name {
	case "set_gap":
		setup = "Use a project with scene 01."
	case "overlap":
		setup = "Use recorded neighboring scenes 01 and 02."
	case "clear_join":
		setup = "Use scenes 01 and 02 with a stored gap or overlap."
	case "place":
		setup = programPlacementSetup
	case "restore":
		setup = "Commit a program arrangement with scene 01."
	}
	return document(authoringMethod(params, true, func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(programView)
		if v.base || v.snapshot != nil {
			return nil, errReadOnlyView
		}
		return invoke(v, call)
	}), "program."+name+"("+signature+", issue=None)", description, "None", audioUnits, requiring(programExample+example, setup), "ISSUE_REMEDY_REQUIRED")
}

func programSceneParameter(name string, optional bool) script.Parameter {
	return script.Parameter{Name: name, Optional: optional, Types: []string{"string", "scene"}}
}

func programSceneArgument(arg any) (string, error) {
	switch value := arg.(type) {
	case string:
		return strings.TrimPrefix(value, project.ScenePrefix), nil
	case *script.Object:
		if v, ok := value.Data.(sceneView); ok {
			return v.id, nil
		}
	}
	return "", fmt.Errorf("supply a scene or its ID")
}

func programJoin(clear bool) func(programView, *script.Call) (any, error) {
	return func(v programView, call *script.Call) (any, error) {
		a, err := programSceneArgument(call.Arguments["first"])
		if err != nil {
			return nil, err
		}
		b, err := programSceneArgument(call.Arguments["second"])
		if err != nil {
			return nil, err
		}
		ms, err := integerArg(call, "ms", b, 0)
		if err != nil {
			return nil, err
		}
		return nil, v.run.SetProgramJoin(a, b, ms, clear, issueArgument(call))
	}
}

func programPositionParams() []script.Parameter {
	return []script.Parameter{timeParameter("at_ms", true), programSceneParameter("after", true), programSceneParameter("before", true), timeParameter("offset_ms", true), {Name: "at", Optional: true}}
}

func programTreatmentParams() []script.Parameter {
	out := []script.Parameter{}
	for _, name := range []string{"gain_db", "pan", "fade_in_ms", "fade_out_ms", "replace_ms", "until", "crossfade_ms", "duck_db", "normalize_peak"} {
		out = append(out, script.Parameter{Name: name, Optional: true})
	}
	return out
}

func programPosition(call *script.Call, id string) (*project.ScriptProgramPosition, error) {
	p := &project.ScriptProgramPosition{}
	var err error
	p.OffsetMS, err = integerArg(call, "offset_ms", id, 0)
	if err != nil {
		return nil, err
	}
	if p.OffsetMS > 1<<52 || p.OffsetMS < -(1<<52) {
		return nil, project.InvalidPlacement(id, "use an offset within the program clock")
	}
	var count int
	for _, arg := range []string{"at_ms", "before", "after", "at"} {
		if call.Arguments[arg] == nil {
			continue
		}
		count++
		switch arg {
		case "at_ms":
			at, err := integerArg(call, arg, id, 0)
			if err != nil {
				return nil, err
			}
			p.AtMS = &at
		case "before", "after":
			p.Scene, err = programSceneArgument(call.Arguments[arg])
			if err != nil {
				return nil, err
			}
			p.After = arg == "after"
		default:
			return nil, project.InvalidPlacement(id, "use a program time or a scene anchor here, or scene.place for a gap or a take marker")
		}
	}
	if count != 1 {
		return nil, project.InvalidPlacement(id, "supply one of at_ms, before or after")
	}
	return p, nil
}

func programTreatmentArgs(call *script.Call, id string) (project.ScriptProgramPlacement, error) {
	var p project.ScriptProgramPlacement
	var err error
	for _, field := range []struct {
		name string
		dest *int64
	}{{"fade_in_ms", &p.FadeInMS}, {"fade_out_ms", &p.FadeOutMS}, {"replace_ms", &p.ReplaceMS}, {"crossfade_ms", &p.CrossfadeMS}} {
		*field.dest, err = integerArg(call, field.name, id, 0)
		if err != nil {
			return p, err
		}
	}
	for _, field := range []struct {
		name string
		dest *float64
	}{{"gain_db", &p.GainDB}, {"pan", &p.Pan}, {"duck_db", &p.DuckDB}} {
		if arg := call.Arguments[field.name]; arg != nil {
			*field.dest, err = argumentNumber(field.name, arg)
			if err != nil {
				return p, err
			}
		}
	}
	if arg := call.Arguments["normalize_peak"]; arg != nil {
		n, err := argumentNumber("normalize_peak", arg)
		if err != nil {
			return p, err
		}
		p.NormalizePeak = &n
	}
	if until := call.Arguments["until"]; until == "end" {
		p.UntilEnd = true
	} else if until != nil {
		ms, ok := until.(int64)
		if !ok {
			return p, project.InvalidPlacement(id, `use a program time or until="end"`)
		}
		p.UntilMS = &ms
	}
	return p, nil
}

const programPlacementSetup = "Use a project with a sound named bell and a program placement ID bell for placement lookups."

type programPlacementView struct {
	programView
	id string
}

func programPlacementObject(v programView, id string) *script.Object {
	return &script.Object{Type: "program.placement", Key: "program:placement:" + id, Data: programPlacementView{v, id}}
}

func (v programPlacementView) result() (any, error) {
	p, err := v.state()
	if err != nil {
		return nil, err
	}
	item, err := p.Placement(v.id)
	if err != nil {
		return nil, err
	}
	out := passageRange(item.StartFrame, item.EndFrame)
	out["id"], out["sound"], out["ref"] = item.ID, item.Sound, "program:placement:"+item.ID
	out["gain_db"], out["pan"], out["offset_ms"] = item.GainDB, item.Pan, item.Position.OffsetMS
	out["fade_in_ms"], out["fade_out_ms"] = item.FadeInMS, item.FadeOutMS
	out["replace_ms"], out["duck_db"], out["crossfade_ms"] = item.ReplaceMS, item.DuckDB, item.CrossfadeMS
	out["normalize_peak"], out["until"] = nil, nil
	if item.NormalizePeak != nil {
		out["normalize_peak"] = *item.NormalizePeak
	}
	if item.UntilMS != nil {
		out["until"] = *item.UntilMS
	}
	if item.UntilEnd {
		out["until"] = "end"
	}
	out["direct_end_frame"], out["direct_end_ms"] = item.DirectEndFrame, durationMS(item.DirectEndFrame)
	out["unresolved_reason"] = item.UnresolvedReason
	out["anchor"] = item.Position.Scene
	for _, key := range []string{"start_frame", "end_frame", "start_ms", "end_ms", "direct_end_frame", "direct_end_ms"} {
		if !item.HasTiming {
			out[key] = nil
		}
	}
	return out, nil
}

func programPlacementType() script.ObjectType {
	members := recordMembers("program.placement", []string{"id", "ref", "sound", "start_ms", "end_ms", "start_frame", "end_frame", "direct_end_ms", "direct_end_frame", "gain_db", "pan", "offset_ms", "anchor", "unresolved_reason", "fade_in_ms", "fade_out_ms", "replace_ms", "duck_db", "crossfade_ms", "normalize_peak", "until"})
	for _, op := range []struct {
		name, action, args, example string
		params                      []script.Parameter
	}{
		{"remove", "remove", "", `p.remove()`, nil},
		{"confirm_timing", "confirm", "", `p.confirm_timing()`, nil},
		{"set_position", "position", "at_ms=None, after=None, before=None, offset_ms=0, at=None", `p.set_position(at_ms=200)`, programPositionParams()},
		{"set_gain", "gain", "gain_db", `p.set_gain(-6)`, []script.Parameter{{Name: "gain_db"}}},
		{"adjust_gain", "adjust", "delta_db", `p.adjust_gain(-2)`, []script.Parameter{{Name: "delta_db"}}},
		{"set_pan", "pan", "pan", `p.set_pan(0.3)`, []script.Parameter{{Name: "pan"}}},
		{"set_audio", "audio", "audio", `p.set_audio(project.sound("bell").audio)`, []script.Parameter{parameter("audio", "Audio", false)}},
		{"set_fades", "fades", "fade_in_ms=0, fade_out_ms=0", `p.set_fades(fade_in_ms=10)`, []script.Parameter{timeParameter("fade_in_ms", true), timeParameter("fade_out_ms", true)}},
	} {
		args := op.args
		if args != "" {
			args += ", "
		}
		params := append(op.params, script.Parameter{Name: "issue", Optional: true, Types: []string{"string", "issue"}})
		members[op.name] = document(authoringMethod(params, true, func(call *script.Call) (any, error) {
			v := call.Receiver.Data.(programPlacementView)
			if v.base || v.snapshot != nil {
				return nil, errReadOnlyView
			}
			var position *project.ScriptProgramPosition
			var err error
			if op.action == "position" {
				position, err = programPosition(call, v.id)
				if err != nil {
					return nil, err
				}
			}
			settings, err := programTreatmentArgs(call, v.id)
			if err != nil {
				return nil, err
			}
			var audio project.ScriptAudio
			if op.action == "audio" {
				audio = passageAudio(call.Arguments["audio"])
			}
			if op.action == "adjust" {
				delta, err := argumentNumber("delta_db", call.Arguments["delta_db"])
				if err != nil {
					return nil, err
				}
				settings.GainDB = delta
			}
			return nil, v.run.ChangeProgramPlacement(v.id, op.action, issueArgument(call), audio, position, settings)
		}), "program.placement."+op.name+"("+args+"issue=None)", "Update this program placement.", "None", audioUnits,
			requiring(programExample+`p = program.placement("bell")`+"\n"+op.example, programPlacementSetup))
	}
	return withSummary(members, "program.placement", requiring(programExample+`report(program.placement("bell").summary())`, programPlacementSetup))
}

type occurrenceView struct {
	hit   project.ProgramOccurrence
	audio project.ScriptAudio
}

func (v occurrenceView) result() (any, error) {
	h := v.hit
	var scene any
	var sceneMS any
	if h.Scene != "" {
		scene = recordObject("program.scene", project.ScenePrefix+h.Scene, "", record{"id": h.Scene, "ref": project.ScenePrefix + h.Scene})
		sceneMS = (h.AtFrame - h.SceneStart) / framesPerMS
	}
	var score any
	if h.Score != nil {
		score = *h.Score
	}
	treatment, err := jsonScriptValue(h.Treatment)
	if err != nil {
		return nil, err
	}
	return map[string]any{"scene": scene, "scene_ms": sceneMS, "at_ms": h.AtFrame / framesPerMS, "method": h.Method, "approximate": h.Approximate, "score": score, "treatment": treatment}, nil
}

func occurrenceType() script.ObjectType {
	example := requiring(programExample+`hits = review.occurrences(program.render(), project.sound("bell"))`, programPlacementSetup)
	members := recordMembers("occurrence", []string{"scene", "scene_ms", "at_ms", "method", "approximate", "score", "treatment"})
	members["excerpt"] = document(authoringMethod([]script.Parameter{timeParameter("before_ms", true), timeParameter("after_ms", true), parameter("tail", "bool", true)}, false, func(call *script.Call) (any, error) {
		v := call.Receiver.Data.(occurrenceView)
		before, err := integerArg(call, "before_ms", "occurrence", 0)
		if err != nil {
			return nil, err
		}
		after, err := integerArg(call, "after_ms", "occurrence", 0)
		if err != nil {
			return nil, err
		}
		tail, _ := call.Arguments["tail"].(bool)
		audio, err := v.audio.OccurrenceExcerpt(v.hit, before, after, tail)
		if err != nil {
			return nil, err
		}
		return audioObject(audio), nil
	}), "occurrence.excerpt(before_ms=0, after_ms=0, tail=False)", "Read the occurrence with optional context and tail.", "Audio", audioUnits, example)
	return withSummary(members, "occurrence", example)
}

func (h *host) programOccurrences() script.Operation {
	return document(authoringMethod([]script.Parameter{parameter("program_audio", "Audio", false), {Name: "sound", Types: []string{"sound", "string"}}, parameter("include_embedded", "bool", true)}, false, func(call *script.Call) (any, error) {
		audio := passageAudio(call.Arguments["program_audio"])
		var id string
		var base bool
		switch arg := call.Arguments["sound"].(type) {
		case string:
			id = arg
		case *script.Object:
			id = arg.Key
			if view, ok := arg.Data.(soundView); ok {
				base = view.base
			}
		}
		embedded, _ := call.Arguments["include_embedded"].(bool)
		var sample *project.ScriptAudio
		if embedded {
			sound, err := h.changeRun.Sound(id, base)
			if err != nil {
				return nil, err
			}
			wave, err := h.changeRun.SoundAudio(call.Context, sound, base)
			if err != nil {
				return nil, err
			}
			sample = &wave
		}
		hits, err := audio.Occurrences(id, sample, h.audioReadOptions(call, audio))
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(hits))
		for i, hit := range hits {
			out = append(out, &script.Object{Type: "occurrence", Key: fmt.Sprintf("occurrence:%d:%d", hit.AtFrame, i), Data: occurrenceView{hit, audio}})
		}
		return out, nil
	}), "review.occurrences(program_audio, sound, include_embedded=False)", "Find placed sounds and optionally similar embedded audio.", "list of occurrence", audioUnits,
		requiring(programExample+`report(review.occurrences(program.render(), project.sound("bell")))`, programPlacementSetup))
}

func (h *host) programCandidateListen() script.Operation {
	return document(authoringMethod([]script.Parameter{timeParameter("start_ms", false), timeParameter("end_ms", false)}, true, func(call *script.Call) (any, error) {
		view, ok := call.Receiver.Data.(changeView)
		if !ok || view.program == nil {
			return nil, fmt.Errorf("listen on a project candidate within the script that created it")
		}
		id := view.record["id"].(string)
		start, err := integerArg(call, "start_ms", id, 0)
		if err != nil {
			return nil, err
		}
		end, err := integerArg(call, "end_ms", id, 0)
		if err != nil {
			return nil, err
		}
		audio, err := view.program.CandidateAudio(call.Context, h.changeRun, start, end)
		if err != nil {
			return nil, err
		}
		return nil, h.listenAudio(call, audio, view.record["label"].(string), id)
	}), "change.listen(start_ms, end_ms)", "Listen to a range of the program frozen by project.candidate.", "None", audioUnits,
		requiring(`project.candidate("Arrangement").listen(0, 50)`, mixSetup), "PLAYBACK_RANGE")
}
