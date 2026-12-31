package hosted

import (
	"go.starlark.net/starlark"

	"github.com/lurkshark/cue/packages/cue/internal/project"
)

type Example struct {
	Args     []string `json:"args"`
	Stdin    string   `json:"stdin,omitempty"`
	Requires string   `json:"requires,omitempty"`
}

type Symbol struct {
	Name        string    `json:"name"`
	Signature   string    `json:"signature"`
	Returns     string    `json:"returns"`
	Description string    `json:"description"`
	Modes       []string  `json:"modes"`
	Units       string    `json:"units,omitempty"`
	Examples    []Example `json:"examples"`
}

type member struct {
	Symbol
	runOnly bool
	get     func(*object) (starlark.Value, error)
}

type family struct {
	name    string
	members []member
}

var families = []family{
	{"project", []member{
		property("title", "string", "The current title answer, or an empty string before it is supplied.", "project.title", "", func(o *object) (starlark.Value, error) {
			return starlark.String(o.view().Title), nil
		}),
		revision("project.revision"),
		property("scenes", "list[Scene]", "Active scenes in playback order, including drafts.", "project.scenes", "", projectScenes),
		withPrerequisite(property("program", "Program", "Inspect and edit the active program assembly.",
			"project.program.render()", "", projectProgram), programPrerequisite),
		lookup("scene", "id", "Scene", "Find a scene by bare catalog ID, including a retired scene.",
			"project.scene(project.scenes[0].id) if project.scenes else None", "", projectScene),
		lookup("voice", "id", "Voice", "Find a voice card by bare catalog ID.",
			`project.voice("narrator")`, "Import a voice card with ID narrator.", projectVoice),
		lookup("take", "id", "Take", "Find a retained take by bare catalog ID.",
			`project.take("local-01")`, "Import a take with ID local-01.", projectTake),
		lookup("source", "id", "Source", "Find an imported story by bare catalog ID.",
			`project.source("story")`, "Import a source with ID story.", projectSource),
		lookup("sound", "id", "Sound", "Find a reusable sound by bare catalog ID.",
			`project.sound("bell")`, "Import a sound with ID bell.", projectSound),
		runMember("add_sound", "add_sound(id: string, audio: Audio)", "Sound",
			"Stage an immutable stereo sound. Use run --apply to save it.",
			`report(project.add_sound("bell-copy", project.sound("bell").audio))`, "Import a sound with ID bell and use an unused sound ID bell-copy.", projectAddSound),
		runMember("set_strategy", "set_strategy(strategy: string)", "None", "Stage a versioned strategy from cue strategies and validate the active scripts against it. Preview impact to see changed jobs and missing bindings.",
			`project.set_strategy("integrated-scene@2")`, "", projectSetStrategy),
		runMember("add_voice", "add_voice(id: string, name: string, direction: string, character: string = \"\")", "Voice",
			"Create a voice card with optional character notes.",
			`report(project.add_voice("iris", name="Iris", direction="Warm and dry."))`, "Use an unused voice ID.", projectAddVoice),
		runMember("add_scene", "add_scene(id: string, title: string, source: Source)", "Scene",
			"Append a draft or fill the empty opening draft in place.",
			`report(project.add_scene("01", title="Sorting Office", source=project.source("story")))`,
			"Import a source with ID story and use a project with an empty or unused scene 01.", projectAddScene),
		runMember("retire_scene", "retire_scene(id: string, reason: string)", "None",
			"Remove a scene from active work and record the reason.",
			`project.retire_scene("01", "Hold the opening for rehearsal.")`, "Create an active scene 01.", projectRetireScene),
		runMember("restore_scene", "restore_scene(id: string, reason: string)", "None",
			"Return a retired scene to its previous place in playback order.",
			`project.restore_scene("01", "Resume rehearsal.")`, "Retire scene 01.", projectRestoreScene),
		runMember("base", "base", "project", "The immutable starting snapshot.",
			"report(project.base.revision)", "", projectBase),
		projectStatusMember(),
		queryMember("history", "Return chronological decisions or the evidence history for a target.", historyQuery),
		queryMember("issues", "Return ordered issue reports and verification evidence.", issuesQuery),
		queryMember("proposals", "Return saved comparison summaries or detail for a proposal ID.", proposalsQuery),
		billingMember("budget", "dict", "Read the project limit, confirmed charges, outstanding holds, availability, pending counts, and overruns.",
			"integer USD micros and job counts", budgetQuery),
		billingMember("jobs", "list[dict]", "Read provider jobs in recorded order with settlement amounts and recovery commands for outstanding charges.",
			"integer USD micros", jobsQuery),
		runMember("issue", "issue(scene: string, report: dict)", "Issue",
			"Stage a command-format issue report or reopen the identical current issue.",
			issueExample+"\nreport(i.issue_version)", issuePrerequisite, projectIssue),
		runMember("candidate", "candidate(label: string)", "Candidate",
			"Freeze the staged program and its scene edits for an independent alternative. Candidate.listen uses the frozen program clock.",
			`c = project.candidate(label="Program timing")
c.listen(0, 1)
c.propose()`, programPrerequisite, projectCandidate),
		property("brief", "Brief", "The working production brief.", "project.brief.title", "", projectBrief),
		runMember("impact", "impact()", "Impact", "Inspect the cumulative effect of staged edits.",
			"report(project.impact().summary())", "", projectImpact),
		runMember("link_repair", "link_repair(id: string, version: string)", "None",
			"Link the current issue version to a staged performance repair.",
			`project.link_repair("interruption", "<issue_version>")`, "Supply the current issue version from cue issues interruption.", linkRepair),
	}},
	{"Scene", []member{
		identity("[s.id for s in project.scenes]"),
		revision("[s.revision for s in project.scenes]"),
		property("title", "string", "The scene's authored title.", "[s.title for s in project.scenes]", "", sceneTitle),
		property("location", "string", "The scene's location name.", "[s.location for s in project.scenes]", "", sceneLocation),
		property("exterior", "bool | None", "Whether the authored location is exterior, when supplied.", "[s.exterior for s in project.scenes]", "", sceneExterior),
		property("cues", "list[Cue]", "Cues in authored order.", "[s.cues for s in project.scenes]", "", sceneCues),
		property("stale", "bool", "Whether the scene's recorded verdict has lost coverage for its current inputs.",
			"[s.id for s in project.scenes if s.stale]", "", sceneStale),
		lookup("take", "job", "Take | None", "Read the current raw selection. Use performance, or a sound cue ID for a layered sound job.",
			`[s.take("performance") for s in project.scenes]`, "", sceneTake),
		withPrerequisite(property("edit", "SceneEdit", "Read the active integrated performance edit.",
			`project.scene("01").edit.audio`, "", sceneEdit), "Select an integrated performance in scene 01."),
		lookup("edit_at", "id", "SceneEdit", "Read a saved scene edit by its bare edit ID or a saved proposal by its proposal ID. Pass .audio to scene.set_edit to stage that version against the live edit.",
			`project.scene("01").edit_at("EDIT_ID").audio`, "Commit an edit in scene 01 and replace EDIT_ID with its ID from cue takes 01, omitting the edit: prefix.", sceneEditAt),
		withPrerequisite(property("mix", "SceneMix", "Read the scene mix.",
			`project.scene("01").mix.render()`, "", sceneMix), "Select an integrated performance or commit a layered mix in scene 01."),
		scenePlaceMember(),
		withUnits(runMember("set_envelopes", "set_envelopes(master_sha256: string, intervals: list[dict])", "None",
			"Stage all dry master gain intervals before placements. Supply start_ms and end_ms, exactly one of mute=True or gain_db (-96 to +24), and optional fade_in_ms and fade_out_ms. Use an empty list to clear. Audition the dry edit and recheck the intervals if its master_sha256 changes.",
			`project.scene("01").set_envelopes("MASTER_SHA256", [{"start_ms": 100, "end_ms": 120, "gain_db": -6, "fade_in_ms": 2, "fade_out_ms": 2}])`,
			"Select a performance at least 120 ms long for scene 01, then substitute master_sha256 from cue mix-check 01.", sceneSetEnvelopes), "dry master milliseconds and decibels"),
		lookup("placement", "id", "Placement", "Find a placement by its bare ID in this scene.",
			`project.scene("01").placement("gate")`, placementLookupPrerequisite, scenePlacement),
		lookup("placements", "sound_id", "list[Placement]", "Find all occurrences of a library sound in placement order.",
			`project.scene("01").placements("bell")`, "Create scene 01.", scenePlacements),
		runMember("set_edit", "set_edit(audio: Audio, issue: string = omitted)", "None",
			"Stage immutable performance audio. An optional issue ID links its current version.",
			`s = project.scene("01")`+"\n"+`s.set_edit(s.edit.audio.gain(-2))`, "Select an integrated performance in scene 01.", setSceneEdit),
		runMember("candidate", "candidate(label: string, edit: Audio, issue: string = omitted)", "Candidate",
			"Capture staged changes and an alternative performance edit without installing it. An optional issue ID links its current version.",
			candidateExample, "Select an integrated performance in scene 01.", sceneCandidate),
		lookup("line", "id", "Line", "Find a dialogue cue by bare ID.",
			`project.scene("01").line("opening")`, "Create scene 01 with a dialogue cue named opening.", sceneLine),
		property("script", "Script", "The canonical scene script.", "project.scenes[0].script if project.scenes else None", "", sceneScript),
		runMember("set_document", "set_document(document: dict)", "None",
			"Replace the whole scene with a cue import scene document. Start with scene.script.document() to preserve other fields.",
			`scene = project.scene("01")
document = scene.script.document()
document["beat"] = "Lina hears the call twice."
scene.set_document(document)`, "Create an active scene 01.", sceneSetDocument),
		runMember("set_location", "set_location(name: string, exterior: bool = False)", "None", "Stage the location name and exterior flag.",
			`project.scene("01").set_location("office", exterior=False)`, "Create an active scene 01.", sceneSetLocation),
		runMember("say", "say(voice: Voice, text: string, id: string, direction: string = \"\")", "None", "Append a dialogue cue and its delivery direction.",
			`project.scene("01").say(project.voice("iris"), "The bell rang.", id="iris-01", direction="Quietly.")`,
			"Create an active scene 01 with an unused cue ID iris-01 and a voice card with ID iris.", sceneSay),
		withUnits(runMember("effect", "effect(sound: string, description: string, id: string, duration_ms: int = 1000)", "None",
			"Append a planned sound effect with a positive duration.",
			`project.scene("01").effect("bell", description="Two quick strikes.", id="signal", duration_ms=650)`,
			"Create an active scene 01 with an unused cue ID signal.", sceneEffect), "milliseconds"),
		withUnits(runMember("pause", "pause(duration_ms: int, id: string)", "None", "Append a pause with a positive duration.",
			`project.scene("01").pause(800, id="wait")`, "Create an active scene 01 with an unused cue ID wait.", scenePause), "milliseconds"),
	}},
	{"Script", []member{scriptSummaryMember(), scriptDocumentMember()}},
	{"Source", []member{
		withPrerequisite(identity(`project.source("story").id`), "Import a source with ID story."),
	}},
	{"Sound", []member{
		withPrerequisite(identity(`project.sound("bell").id`), "Import a sound with ID bell."),
		withPrerequisite(property("audio", "Audio", "Read the saved stereo samples on the sound's own clock.",
			`project.sound("bell").audio`, "48 kHz frames", soundAudio), "Import a sound with ID bell."),
	}},
	{"Cue", []member{
		identity("[c.id for s in project.scenes for c in s.cues]"),
		revision("[c.revision for s in project.scenes for c in s.cues]"),
		property("kind", "string", "The authored cue kind.", "[c.kind for s in project.scenes for c in s.cues]", "", func(o *object) (starlark.Value, error) {
			return starlark.String(o.data.(project.Cue).Kind), nil
		}),
		property("start_ms", "int | None", "Authored start on the scene clock, when supplied.",
			"[c.start_ms for s in project.scenes for c in s.cues]", "milliseconds", cueStart),
		property("duration_ms", "int | None", "Authored cue duration, when supplied.",
			"[c.duration_ms for s in project.scenes for c in s.cues]", "milliseconds", cueDuration),
	}},
	{"Voice", []member{
		withPrerequisite(identity(`project.voice("narrator").id`), "Import a voice card with ID narrator."),
		withPrerequisite(revision(`project.voice("narrator").revision`), "Import a voice card with ID narrator."),
		withPrerequisite(property("generation_digest", "string | None", "WAV digest of the active generation binding, when present.",
			`project.voice("narrator").generation_digest`, "", voiceGenerationDigest), "Import a voice card with ID narrator."),
		withPrerequisite(property("direction", "string", "Voice direction. Assign a nonblank value to stage a change in cue run.",
			`project.voice("narrator").direction`, "", voiceDirection), "Import a voice card with ID narrator."),
		runMember("set_reference", "set_reference(take: Take, purpose: string)", "None",
			"Stage a verified audition as a generation reference or a local listening sample. For generation, pass --permit-generation VOICE=take:ID on apply.",
			`project.voice("narrator").set_reference(project.take("AUDITION_ID"), purpose="listening")`,
			"Import a verified audition and a voice card. Replace AUDITION_ID with the bare take ID returned by cue import audition.", setVoiceReference),
	}},
	{"Brief", []member{
		property("title", "string", "The current working title.", "project.brief.title", "", func(o *object) (starlark.Value, error) {
			return starlark.String(o.view().Title), nil
		}),
		withPrerequisite(property("bible", "string", "The frozen or staged long-form Markdown brief.",
			"project.brief.bible", "", func(o *object) (starlark.Value, error) {
				bible, err := o.view().Bible()
				return starlark.String(bible), err
			}), "Freeze the production brief with cue setup."),
		runMember("update", "update(*, title: string = omitted, bible: string = omitted)", "None",
			"Stage a working title or replace the frozen Markdown brief.",
			`project.brief.update(title="Harbor at Night")`, "", briefUpdate),
	}},
	{"Line", []member{
		withPrerequisite(property("text", "string", "The canonical dialogue text.", `project.scene("01").line("opening").text`,
			"", lineText), "Create scene 01 with a dialogue cue named opening."),
		runMember("set_text", "set_text(text: string)", "None", "Stage a change to the line's canonical text.",
			`project.scene("01").line("opening").set_text("The harbor light is on.")`,
			"Create scene 01 with a dialogue cue named opening.", lineSetText),
	}},
	{"Impact", []member{
		runMember("summary", "summary()", "dict", "Return affected scenes, recording dependencies, decisions, and listening work.",
			"report(project.impact().summary())", "", impactSummary),
	}},
	{"Issue", []member{
		runMember("issue_version", "issue_version", "string", "Read the current staged issue version.",
			issueExample+"\nreport(i.issue_version)", issuePrerequisite, issueVersion),
		runMember("resolve", "resolve(action: string, *, version: string, reason: string)", "string",
			"Stage a remedy under the caller's agent authority and return the new version.",
			issueExample+`
report(i.resolve("accept", version=i.issue_version, reason="The line is clear."))`,
			issuePrerequisite+" Offer acceptance and leave the issue open under delegated policy.", issueResolve),
		withUnits(runMember("verify", "verify(outcome: string, ref: string, start_ms: int, end_ms: int, *, version: string, evidence: string)", "string",
			"Stage a recheck of the applicable committed audio and return the new version.",
			issueExample+`
report(i.verify("pass", r["ref"], r["start_ms"], r["end_ms"], version=i.issue_version, evidence="Rechecked the line."))`,
			issuePrerequisite+" Record an acceptance choice first.", issueVerify), "milliseconds in the cited audio clock"),
	}},
	{"review", []member{
		reviewMember("probe", "probe(audio: Audio)", "Measure the exact 48 kHz stereo WAV represented by an Audio value.",
			"review.probe(audio.silence(20))", "48 kHz frames and milliseconds", reviewMeasurement("probe", probeAudio)),
		reviewMember("windows", "windows(audio: Audio)", "Plan overlapping listening windows through the Audio value's final frame.",
			"review.windows(audio.silence(20))", "48 kHz frames and milliseconds", reviewMeasurement("windows", audioWindows)),
		reviewMember("analyze", "analyze(audio: Audio, start_ms: int, end_ms: int)", "Measure a half-open interval on the supplied Audio value's clock.",
			"review.analyze(audio.silence(20), 2, 15)", "milliseconds relative to the Audio value", reviewMeasurement("analyze", analyzeAudio)),
		reviewAudioMember("reel", "reel(parts: list | Audio, sample: Audio | None = None, before_ms: int = 0, after_ms: int = 0, match_level: bool = False)",
			"Build a stereo reel from Audio values or (label, Audio) pairs. With a dry sample, combine known render placements and approximate waveform matches.",
			`review.reel([("First", audio.silence(20)), ("Second", audio.silence(30))])`, "milliseconds and 48 kHz reel frames", reviewReel),
		reviewAudioMember("compare", "compare(before: Audio, after: Audio, around: string = omitted, before_range: list = omitted, after_range: list = omitted, before_ms: int = 0, after_ms: int = 0, match_level: bool = False)",
			"Compare the placement with the same bare ID on each render, or compare explicit half-open ranges.",
			"review.compare(audio.silence(20), audio.silence(30), before_range=[0, 20], after_range=[0, 30])", "milliseconds and 48 kHz reel frames", reviewCompare),
		reviewMember("term_matches", "term_matches(term: string, scene: string = omitted, audio: Audio | None = None)",
			"Find canonical occurrences and map available raw timing onto the supplied Audio value.",
			`review.term_matches("lantern")`, "milliseconds and 48 kHz result frames", termMatches),
	}},
	{"audio", []member{
		audioOperation("silence", "silence(ms: int)", "Create silence with an exact working frame count.",
			"audio.silence(20)", "milliseconds", audioSilence),
		audioOperation("treat", "treat(source: Audio, *, fade_in_ms: int = 0, fade_out_ms: int = 0, gain_db: number = 0, pan: number = 0, acoustics: dict = {})",
			"Return treated stereo audio. Acoustics accepts highpass_hz and lowpass_hz above 0 and below 24000, width from 0 to 2, end_pan from -1 to 1, and up to twelve reflections. Each reflection requires delay_ms from 1 to 500 and negative gain_db, with optional pan and lowpass_hz. See cue help treat for the shared settings.",
			`audio.treat(audio.silence(20), gain_db=-3, acoustics={"lowpass_hz": 2500, "reflections": [{"delay_ms": 25, "gain_db": -9}]})`,
			"whole milliseconds, decibels, hertz, and stereo balance from -1 to 1", audioTreat),
		audioEdit("join", "join(parts: list[Audio] | tuple[Audio], crossfade_ms: int | list[int] | tuple[int] = 0)", "Join ordered audio parts with equal-power overlaps. Supply one duration for all joins or one per join. Use silence for an explicit gap. The result maps every contributor.",
			"audio.join([audio.silence(20), audio.silence(40)], crossfade_ms=5)", "milliseconds", audioJoin),
		audioEdit("join_frames", "join_frames(parts: list[Audio] | tuple[Audio], crossfade_frames: int | list[int] | tuple[int] = 0)", "Join ordered audio parts with equal-power overlaps measured in exact frames. Supply one duration for all joins or one per join.",
			"audio.join_frames([audio.silence(20), audio.silence(40)], crossfade_frames=[61])", "48 kHz working frames", audioJoin),
	}},
	{"Audio", []member{
		audioOperation("clip", "clip(start: int, end: int)", "Select a half-open interval relative to this audio value.",
			"audio.silence(20).clip(2, 10)", "milliseconds", audioClip),
		audioOperation("clip_frames", "clip_frames(start: int, end: int)", "Select a half-open range of exact frames relative to this audio value.",
			"audio.silence(20).clip_frames(60, 90)", "48 kHz working frames", audioClip),
		audioOperation("gain", "gain(db: int | float)", "Return audio with a relative gain adjustment on both channels.",
			"audio.silence(20).gain(-3)", "decibels", audioGain),
		audioOperation("fade", "fade(in_ms: int, out_ms: int)", "Return audio with linear fades at its edges.",
			"audio.silence(20).fade(3, 5)", "milliseconds", audioFade),
		audioEdit("insert", "insert(at: int, material: Audio, crossfade_ms: int = 0)", "Insert material at a point in this audio with the requested equal-power overlap at each resulting join.",
			"audio.silence(20).insert(10, audio.silence(8), crossfade_ms=2)", "milliseconds", audioInsert),
		audioEdit("insert_frames", "insert_frames(at: int, material: Audio, crossfade_frames: int = 0)", "Insert material with an exact frame offset and overlap.",
			"audio.silence(20).insert_frames(300, audio.silence(8), crossfade_frames=49)", "48 kHz working frames", audioInsert),
		audioEdit("replace", "replace(start: int, end: int, material: Audio)", "Replace a half-open interval and close the joins. Reports include quieter boundary suggestions for abrupt cuts.",
			"audio.silence(20).replace(2, 10, audio.silence(6))", "milliseconds", audioReplace),
		audioEdit("replace_frames", "replace_frames(start: int, end: int, material: Audio)", "Replace a half-open interval of exact frames and close the joins.",
			"audio.silence(20).replace_frames(60, 90, audio.silence(6))", "48 kHz working frames", audioReplace),
		audioEdit("remove", "remove(start: int, end: int)", "Remove a half-open interval and close the gap. Reports include quieter boundary suggestions for abrupt cuts.",
			"audio.silence(20).remove(2, 10)", "milliseconds", audioReplace),
		audioEdit("remove_frames", "remove_frames(start: int, end: int)", "Remove a half-open interval of exact frames and close the gap.",
			"audio.silence(20).remove_frames(60, 90)", "48 kHz working frames", audioReplace),
	}},
	{"Take", []member{
		lookup("marker", "name", "Marker", "Reference a named point on this take for Scene.place. Use cue mark to confirm the point.",
			`project.scene("01").take("performance").marker("door-opens")`, "Select a performance take in scene 01 and confirm door-opens with cue mark.", takeMarker),
		takeRequestReferencesMember(),
		withPrerequisite(property("audio", "Audio", "Read the retained recording as immutable 48 kHz stereo audio.",
			`project.scene("01").take("performance").audio`, "48 kHz working frames", takeAudio),
			"Select a performance take in scene 01."),
		identity(`[t.id for t in [s.take("performance") for s in project.scenes] if t != None]`),
		revision(`[t.revision for t in [s.take("performance") for s in project.scenes] if t != None]`),
	}},
	{"Marker", []member{
		identity(`project.scene("01").take("performance").marker("door-opens").id`),
	}},
	{"SceneEdit", []member{
		withPrerequisite(property("audio", "Audio", "Read this version's performance audio with its timing map.",
			`project.scene("01").edit.audio`, "48 kHz working frames", editAudio), "Select an integrated performance in scene 01."),
		withPrerequisite(property("duration_ms", "int", "Read this version's duration rounded up to a whole millisecond.",
			`project.scene("01").edit.duration_ms`, "milliseconds", editDuration), "Select an integrated performance in scene 01."),
		editJoinsMember(),
	}},
	{"Program", []member{
		programEditMember(),
		programHistoryMember(),
		programAtMember(),
		programSetEditMember(),

		withPrerequisite(audioOperation("render", "render(*, gap_ms: int = 0, gap_before_ms: dict = {})",
			"Return the active stereo program as immutable audio. With gap keywords, assemble a separate gap-only plan in scene order.",
			`project.program.render(gap_ms=120)`, "whole milliseconds and 48 kHz working frames", renderProgram), programPrerequisite),
		withPrerequisite(audioOperation("master", "master(profile: dict)",
			"Return the mastered program as listenable stereo Audio. See cue help assemble for a complete example. Set gain_db and peak_limit_dbfs to adjust gain and enforce a peak ceiling. Both default to zero. To target loudness, use loudness_lufs from -40 to -5 with optional true_peak_dbtp from -9 to 0, defaulting to -1. Targeting applies one program gain and allows up to 6 dB of peak reduction.",
			`project.program.master({"loudness_lufs": -16, "true_peak_dbtp": -1})`, "LUFS, dBTP, dB, dBFS, and 48 kHz working frames", masterProgram), programPrerequisite),
	}},
	{"SceneMix", []member{
		sceneMixRenderMember(),
		runMember("set_layers", "set_layers(edit: dict)", "None",
			"Stage a version 1 layered draft using the JSON fields from cue help mix-check. Render the staged mix for audition. Use cue run --apply to commit it.",
			`s = project.scene("01")
performance = "take:" + s.take("performance").id
digest = [r["digest"] for r in project.status(scene="01")["review"] if r["ref"] == performance][0]
s.mix.set_layers({"version": 1, "dialogue_sha256": digest})
listen(s.mix.render(), label="Dialogue")`, "Select a performance in a ready layered scene 01.", setLayers),
	}},
	{"Placement", placementMembers()},
	{"production", []member{
		withPrerequisite(productionCompileMember(), compilePrerequisite),
		runMember("audition", "audition(voice: Voice | None, line: Line, direction: string = omitted)", "Request",
			"Build a dry original voice audition for one dialogue line. Use a voice card's direction or supply it explicitly.",
			auditionExample, "Set up the production and give scene 01 a dialogue line with ID opening.", productionAudition),
		runMember("quote", "quote(request: Request)", "Quote",
			"Prepare an offline quote or reuse summary. Only requests matching committed inputs can receive a quote ID.",
			quoteExample, compilePrerequisite, productionQuote),
	}},
	{"Request", []member{
		withPrerequisite(reviewMember("summary", "summary()", "Return the job ID and stable request digest.",
			`production.compile(project.scene("01"))[0].summary()`, "", requestSummary), compilePrerequisite),
	}},
	{"Quote", []member{
		withUnits(runMember("summary", "summary()", "dict",
			"Return the route, request fingerprint, references, historical price, suggested reserve, and applicability.",
			quoteExample, compilePrerequisite, quoteSummary), "milliseconds, UTF-8 bytes, and integer USD micros"),
	}},
	{"Candidate", []member{
		withUnits(runMember("listen", "listen(start: int, end: int)", "None",
			"Audition a half-open stereo window of the captured mix and bind it to this option.",
			candidateExample+"\nc.listen(0, 1)", "Select an integrated performance in scene 01.", candidateListen), "milliseconds in the frozen 48 kHz scene or program clock"),
		runMember("propose", "propose()", "None",
			"Nominate this auditioned candidate. Use cue run --propose to save the comparison.",
			candidateExample+"\nc.listen(0, 1)\nc.propose()", "Select an integrated performance in scene 01.", candidatePropose),
	}},
}

const issuePrerequisite = "File issue interruption in scene 01 with no predecessor."
const issueExample = `r = project.issues(target="issue:interruption")["issues"][0]
fields = ["id", "ref", "audio_sha256", "stage", "start_ms", "end_ms", "expected", "observed", "evidence", "remedies", "recommendation", "tradeoffs"]
i = project.issue("01", {k: r[k] for k in fields})`

func queryMember(name, description string, read func(*object, string, string) (any, error)) member {
	return reviewMember(name, name+"(scene: string = omitted, target: string = omitted)",
		description, "project."+name+"()", "", editorialQuery(name, read))
}

func projectStatusMember() member {
	m := queryMember("status", "Return ordered readiness, coverage, and approval tokens. The compact example returns unrecorded active scene refs, the budget, and job refs with unsettled charges.", statusQuery)
	m.Examples = []Example{{Args: []string{"eval", CompactStatusQuery}}}
	return m
}

func billingMember(name, returns, description, units string, read func(*object) (any, error)) member {
	call := name + "()"
	m := property(name, returns, description, "project."+call, units, billingQuery(name, read))
	m.Signature = call
	return m
}

func reviewMember(name, signature, description, example, units string, get func(*object) (starlark.Value, error)) member {
	m := property(name, "dict", description, example, units, get)
	m.Signature = signature
	return m
}

func reviewAudioMember(name, signature, description, example, units string, get func(*object) (starlark.Value, error)) member {
	m := reviewMember(name, signature, description, example, units, get)
	m.Returns = "Audio"
	return m
}

const candidateExample = `s = project.scene("01")
c = s.candidate(label="Lower the performance", edit=s.edit.audio.gain(-2))`

func programEditMember() member {
	m := property("edit", "dict", "Return an editable copy with order, gap_ms, gap_before_ms, dry_pins, transitions, and placements.",
		"project.program.edit()", "whole milliseconds", programEdit)
	m.Signature = "edit()"
	return m
}

func programSetEditMember() member {
	return withUnits(runMember("set_edit", "set_edit(edit: dict)", "None",
		`Stage a copy of a complete program edit. Start with project.program.edit().

Each placement requires id (a unique bare placement ID) and sound_id (a bare library sound ID). Supply either at_ms for an absolute time from program start or chapter (a bare chapter ID) with signed offset_ms from the chapter's start. For chapter-relative placements, optional anchor defaults to "start" and can be "finish" to count from the chapter's end. Negative offset_ms starts the sound before the anchor.

Optional trim_start_ms and trim_end_ms cut from the sound's edges. Optional fade_in_ms and fade_out_ms fade its trimmed edges. Optional gain_db sets its level in dB and pan sets its unitless position from -1 (left) to 1 (right). These six settings default to zero. Optional acoustics holds room settings. Use highpass_hz and lowpass_hz in Hz, width as a unitless ratio, end_pan on the pan scale, and reflections as a list of taps. Each reflection requires delay_ms and gain_db and optionally takes pan and lowpass_hz. See cue help treat for ranges and defaults.

To place a closing sound after the last scene, use its chapter ID, set anchor to "finish", and supply a positive offset_ms.

Each transition requires from and to (bare IDs of adjacent chapters in program order) and overlap_ms (a positive duration). Pin chapters used by gap overrides, transitions, or relative placements in dry_pins. Each dry pin is that chapter's dry_digest from cue program --check. Apply any scene edit first, then run that check to read the new digest.`,
		programLeadInExample, "Use a fresh integrated project with ready scenes 01 and 02 in order and a selected synthetic performance WAV at least three seconds long in each. Use recordings with headroom. Import a 320 ms synthetic bell with cue sound bell bell.wav.", setProgramEdit),
		"Whole milliseconds for every _ms field, decibels for gain_db, hertz for _hz fields.")
}

func programHistoryMember() member {
	m := property("history", "list[dict]", "List committed program edits in order with their IDs, actor, reason, active flag, parent, and changed scenes.",
		"project.program.history()", "", programHistory)
	m.Signature = "history()"
	return m
}

func programAtMember() member {
	m := property("at", "dict", "Retrieve an editable saved program by its history ID. Pass a bare scene ID to retrieve its explicit gap, dry pin, incoming transition, and chapter-relative placements.",
		"project.program.at(project.program.history()[0][\"id\"])", "whole milliseconds", programAt)
	m.Signature = "at(id: string, scene: string = omitted)"
	return withPrerequisite(m, "Commit a program edit first.")
}

func sceneMixRenderMember() member {
	render := property("render", "Audio", "Render the scene mix as immutable audio using a layered draft or the performance with envelopes and placements.",
		`project.scene("01").mix.render()`, "48 kHz working frames", renderSceneMix)
	render.Signature = "render()"
	return withPrerequisite(render, "Select a performance in scene 01.")
}

var listenSymbol = Symbol{
	Name: "listen", Signature: "listen(audio: Audio, label: string)", Returns: "None",
	Description: "Request a labeled stereo audition. Use cue listen HANDLE --out FILE in the same project to play it.",
	Modes:       []string{"run"}, Examples: []Example{
		{Args: []string{"run", "-"}, Stdin: "listen(audio.silence(20), label=\"Silence\")\n"},
	},
}

func audioOperation(name, signature, description, example, units string, call func(*object, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error)) member {
	m := property(name, "Audio", description, example, units, audioMethod(name, call))
	m.Signature = signature
	return m
}

func audioEdit(name, signature, description, example, units string, call func(*object, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error)) member {
	return withUnits(runMember(name, signature, "Audio", description, "report("+example+")", "", audioMethod(name, call)), units)
}

var reportSymbol = Symbol{
	Name: "report", Signature: "report(value, fields: list[string] | tuple[string] | None = None)",
	Returns: "None", Description: "Append a JSON result. Supply fields to project a collection of objects or dictionaries into table rows.",
	Modes: []string{"run"}, Examples: []Example{
		{Args: []string{"run", "-"}, Stdin: "report(project.title)\n"},
		{Args: []string{"run", "-"}, Stdin: "report(project.scenes, fields=[\"id\", \"title\"])\n"},
	},
}

func property(name, returns, description, expression, units string, get func(*object) (starlark.Value, error)) member {
	return member{Symbol: Symbol{
		Name: name, Signature: name, Returns: returns, Description: description, Units: units,
		Modes: []string{"eval", "run"}, Examples: []Example{{Args: []string{"eval", expression}}},
	}, get: get}
}

func runMember(name, signature, returns, description, script, prerequisite string, get func(*object) (starlark.Value, error)) member {
	return member{Symbol: Symbol{
		Name: name, Signature: signature, Returns: returns, Description: description,
		Modes: []string{"run"}, Examples: []Example{{Args: []string{"run", "-"}, Stdin: script + "\n", Requires: prerequisite}},
	}, runOnly: true, get: get}
}

func identity(expression string) member {
	return property("id", "string", "The stable bare catalog ID.", expression, "", func(o *object) (starlark.Value, error) {
		return starlark.String(o.id), nil
	})
}

func revision(expression string) member {
	return property("revision", "string", "The content revision of this value.", expression, "", func(o *object) (starlark.Value, error) {
		return starlark.String(o.revision), nil
	})
}

func lookup(name, parameter, returns, description, expression, prerequisite string, call func(*object, string) (starlark.Value, error)) member {
	m := property(name, returns, description, expression, "", func(o *object) (starlark.Value, error) {
		builtin := starlark.NewBuiltin(o.family+"."+name, func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			var selector string
			if err := starlark.UnpackArgs(b.Name(), args, kwargs, parameter, &selector); err != nil {
				return nil, err
			}
			return call(o, selector)
		})
		return builtin, nil
	})
	m.Signature += "(" + parameter + ": string)"
	return withPrerequisite(m, prerequisite)
}

func withPrerequisite(m member, prerequisite string) member {
	m.Examples[0].Requires = prerequisite
	return m
}

func withUnits(m member, units string) member {
	m.Units = units
	return m
}

func scriptDocumentMember() member {
	m := property("document", "dict", "Return a separate editable copy of the current cue import scene document, including staged edits.",
		"project.scenes[0].script.document() if project.scenes else None", "milliseconds for start_ms and duration_ms", scriptDocument)
	m.Signature = "document()"
	return m
}

func scriptSummaryMember() member {
	m := property("summary", "dict", "Return cues in script order, speaking roles in first-use order, and draft blockers.",
		"project.scenes[0].script.summary() if project.scenes else None", "", scriptSummary)
	m.Signature = "summary()"
	return m
}

func editJoinsMember() member {
	m := property("joins", "list[dict]", "List cuts and overlaps in playback order with labeled stereo context ranges.",
		`project.scene("01").edit.joins()`, "48 kHz edit frames", editJoins)
	m.Signature = "joins()"
	return withPrerequisite(m, "Select an integrated performance in scene 01.")
}

func takeRequestReferencesMember() member {
	m := property("request_references", "list[dict] | None",
		"Return voice, slot, and attachment digest from the latest bound request receipt. None indicates a take without a receipt. An empty list indicates a request with no attachments.",
		`project.scene("01").take("performance").request_references()`, "", takeRequestReferences)
	m.Signature = "request_references()"
	return withPrerequisite(m, "Select a performance take in scene 01.")
}

func FamilyNames() []string {
	names := make([]string, 0, len(families)+3)
	for _, f := range families {
		names = append(names, f.name)
	}
	return append(names, reportSymbol.Name, listenSymbol.Name, "limits", "treatments", "examples")
}

// Symbols returns the whole registry for an empty topic or all.
func Symbols(topic string) []Symbol {
	if topic == "all" {
		topic = ""
	}
	var symbols []Symbol
	for _, f := range families {
		for _, m := range f.members {
			symbol := m.Symbol
			symbol.Name = f.name + "." + symbol.Name
			if topic == "" || topic == f.name || topic == symbol.Name || topic == "treatments" && symbol.Name == "audio.treat" {
				symbol.Signature = f.name + "." + symbol.Signature
				symbols = append(symbols, symbol)
			}
		}
	}
	if topic == "" || topic == reportSymbol.Name {
		symbols = append(symbols, reportSymbol)
	}
	if topic == "" || topic == listenSymbol.Name {
		symbols = append(symbols, listenSymbol)
	}
	for _, example := range discoveryExamples {
		if topic == "" || topic == "examples" || topic == example.Name {
			symbols = append(symbols, example)
		}
	}
	return symbols
}

const placementExample = `project.scene("01").place(project.sound("bell").audio, id="gate", at_ms=1500, anchor="timeline")`
const placementPrerequisite = "Create an active scene 01 and import a sound with ID bell."
const placementLookupPrerequisite = "Create scene 01 and commit a placement with ID gate."
const placementLookupExample = `project.scene("01").placement("gate")`

func scenePlaceMember() member {
	m := withUnits(runMember("place", "place(audio: Audio, id: string, at_ms: int = omitted, anchor: string = omitted, trim_start_ms: int = 0, trim_end_ms: int = 0, fade_in_ms: int = 0, fade_out_ms: int = 0, gain_db: number = 0, pan: number = 0, acoustics: dict = omitted, after: Line = omitted, at: Marker = omitted, offset_ms: int = 0, replace_ms: int = 0)", "Placement",
		"Place a sound at a fixed timeline position, after a confirmed line, or at a named take marker. Apply a source anchor offset in the output clock. A positive replace_ms suppresses dry audio from the resolved start and can affect dialogue under the patch.", placementExample, placementPrerequisite, scenePlace), "milliseconds, decibels, pan from -1 to 1")
	m.Examples = append(m.Examples,
		Example{
			Args: []string{"run", "-"},
			Stdin: "scene = project.scene(\"01\")\n" +
				`scene.place(project.sound("bell").audio, id="reply-bell", after=scene.line("greeting"), offset_ms=35)` + "\n",
			Requires: placementPrerequisite + " Confirm greeting on its selected performance with cue mark.",
		},
		Example{
			Args: []string{"run", "-"},
			Stdin: "scene = project.scene(\"01\")\n" +
				`scene.place(project.sound("bell").audio, id="door-bell", at=scene.take("performance").marker("door-opens"))` + "\n",
			Requires: placementPrerequisite + " Confirm door-opens on its selected performance with cue mark.",
		},
	)
	return m
}

func placementMembers() []member {
	members := []member{
		identity(placementLookupExample + ".id"),
		runMember("adjust_gain", "adjust_gain(db: number)", "None", "Add decibels to this placement's gain.",
			placementLookupExample+".adjust_gain(-3)", placementLookupPrerequisite, placementGain("adjust_gain", true)),
		runMember("set_gain", "set_gain(db: number)", "None", "Replace this placement's gain in decibels.",
			placementLookupExample+".set_gain(-6)", placementLookupPrerequisite, placementGain("set_gain", false)),
		runMember("replace", "replace(audio: Audio)", "None", "Replace the dry sound while keeping this placement's timing and settings.",
			placementLookupExample+`.replace(project.sound("bell").audio)`, placementLookupPrerequisite+" Import a sound with ID bell.", placementReplace),
		runMember("remove", "remove()", "None", "Remove this occurrence from the scene.",
			placementLookupExample+".remove()", placementLookupPrerequisite, placementRemove),
	}
	for _, field := range []struct {
		name, kind, description, units string
		get                            func(project.PlacementInfo) starlark.Value
	}{
		{"sound_id", "string", "Bare ID of the dry sound.", "", func(p project.PlacementInfo) starlark.Value { return starlark.String(p.SoundID) }},
		{"dry_digest", "string", "WAV digest of the dry sound.", "", func(p project.PlacementInfo) starlark.Value { return starlark.String(p.DryDigest) }},
		{"anchor", "string", "Placement anchor on the scene timeline, after a line, or at a marker.", "", func(p project.PlacementInfo) starlark.Value { return starlark.String(p.Anchor) }},
		{"source_start_frame", "int", "First retained frame in the dry sound.", "48 kHz dry frames", func(p project.PlacementInfo) starlark.Value { return starlark.MakeInt64(p.SourceStart) }},
		{"source_end_frame", "int", "Exclusive end of the trimmed dry sound.", "48 kHz dry frames", func(p project.PlacementInfo) starlark.Value { return starlark.MakeInt64(p.SourceEnd) }},
		{"start_frame", "int", "First frame of this occurrence.", "48 kHz scene frames", func(p project.PlacementInfo) starlark.Value { return starlark.MakeInt64(p.StartFrame) }},
		{"direct_end_frame", "int", "Exclusive end of the direct sound.", "48 kHz scene frames", func(p project.PlacementInfo) starlark.Value { return starlark.MakeInt64(p.DirectEndFrame) }},
		{"end_frame", "int", "Exclusive end including reflections.", "48 kHz scene frames", func(p project.PlacementInfo) starlark.Value { return starlark.MakeInt64(p.EndFrame) }},
		{"gain_db", "float", "Gain applied to this occurrence.", "decibels", func(p project.PlacementInfo) starlark.Value { return starlark.Float(p.GainDB) }},
		{"pan", "float", "Starting stereo balance.", "-1 left to 1 right", func(p project.PlacementInfo) starlark.Value { return starlark.Float(p.Pan) }},
	} {
		members = append(members, withPrerequisite(property(field.name, field.kind, field.description,
			placementLookupExample+"."+field.name, field.units, placementField(field.get)), placementLookupPrerequisite))
	}
	return members
}
