package hosted

import _ "embed"

//go:embed examples/repair.star
var repairExample string

//go:embed examples/recurring_sound.star
var recurringSoundExample string

//go:embed examples/voice_attachments.star
var voiceAttachmentsExample string

//go:embed examples/assembly.star
var assemblyExample string

//go:embed examples/program_lead_in.star
var programLeadInExample string

const CompactStatusQuery = `{"unrecorded_scenes": [s["ref"] for s in project.status()["scenes"] if s["readiness"] != "recorded"], ` +
	`"budget": project.budget(), "unsettled_jobs": [j["ref"] for j in project.jobs() if j["charge_micros"] == None and not j.get("archived", False)]}`

var discoveryExamples = []Symbol{
	previewExample("examples.assembly", "Cut and crossfade the opening, lower the second scene, bridge the chapters with a bell and audition the stereo master. See cue help assemble for the full sequence.",
		"Use a fresh integrated project with ready scenes 01 and 02 in order and no gap. Give each a selected synthetic performance WAV at least three seconds long. Import a 320 ms synthetic strike with cue sound bell bell.wav. Applying replaces scene edits and program placements.", assemblyExample),
	previewExample("examples.repair", "Audition three different pause lengths around a synthetic timing defect.",
		"Create a ready integrated scene 01 with an unedited synthetic performance WAV at least 3 seconds long. Use rehearsal signal or room tone at 1000–1200 ms and treat the join at 1400 ms as the defect.", repairExample),
	previewExample("examples.recurring_sound", "Compare the same dry sound with interior and exterior treatments.",
		"Create scenes 01 and 02. Set location to Sorting Office and exterior to false in scene 01, and location to Open Pier and exterior to true in scene 02. Import one short, audible synthetic bell WAV with cue sound bell bell.wav. Use about 320 ms of audio for a short strike.", recurringSoundExample),
	previewExample("examples.voice_attachments", "Audit selected performances for superseded generation attachment digests.",
		"Create an integrated project with a voice named pilot and ready scenes that use it. Permit a synthetic reference and import a synthetic performance in scene 01. Use cue compile to export the exact request and bind it to that selected take with cue import receipt. Then permit a different synthetic WAV. Import a local selected performance for pilot in scene 02 or 03 without a receipt. Use cue help import receipt for the JSON shape. Optionally bind another receipt after the change to see how a current attachment is handled.", voiceAttachmentsExample),
}

func previewExample(name, description, requires, script string) Symbol {
	return Symbol{
		Name: name, Signature: "cue run -", Returns: "preview receipt", Description: description,
		Modes: []string{"run"}, Examples: []Example{{Args: []string{"run", "-"}, Stdin: script, Requires: requires}},
	}
}
