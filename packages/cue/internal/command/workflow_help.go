package command

type workflowHelpExample struct {
	Title       string              `json:"title"`
	Description string              `json:"description,omitempty"`
	Project     string              `json:"project,omitempty"`
	Args        []string            `json:"args"`
	Bind        map[string]string   `json:"bind,omitempty"`
	Requires    []string            `json:"requires,omitempty"`
	Correction  *workflowCorrection `json:"correction,omitempty"`
}

type workflowAdaptation struct {
	VisualAction string `json:"visual_action"`
	Sound        string `json:"sound"`
}

type workflowCorrection struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

func workflowPreview(title, project, code, binding string, files ...string) workflowHelpExample {
	args := []string{"run"}
	for _, file := range files {
		args = append(args, "--file", file)
	}
	args = append(args, "-e", code)
	return workflowHelpExample{
		Title: title, Project: project, Args: args,
		Bind: map[string]string{binding: "changes.0.id"},
	}
}

func workflowApply(reason, project, binding string, flags ...string) workflowHelpExample {
	return workflowHelpExample{
		Title: reason, Project: project,
		Args: append([]string{"apply", "${" + binding + "}", "--reason", reason}, flags...),
	}
}

const gateAction = "The keeper opens the gate."
const gateSound = "The hinge creaks."
const secondBellCue = "[effect bell #second-bell 120ms at 400ms] A fainter strike."
const reversedBellCue = "[effect bell #second-bell 120ms at 80ms] A fainter strike."

var productionHelpPages = []helpPage{
	{
		Topic: "adapt", Usage: []string{"cue help adapt"},
		Summary:  "Decide what the adaptation must preserve, then turn the story into scenes a listener can follow.",
		Previous: []string{"init"}, Next: []string{"cast"},
		Steps: []string{
			"Create an empty practice project with cue init lantern and work inside lantern. Follow next to continue the walkthrough. Run each examples entry in order, passing its args after cue as literal arguments. In bind, each name points to a JSON result field using dots and zero-based indexes. Replace each later ${name} with that value. Pass the entire Starlark script as one argument after -e.",
			"Set the fidelity and target length before you cut. Keep the order of the signal and the keeper's response. Aim for two short scenes with one distinct voice and a recurring bell. Mark Élan for the pronunciation pass.",
			"On the page you can see the keeper open a gate. Let the listener hear the hinge creak, then let the keeper's line establish what's beyond it. Give the returning bell a dramatic purpose so the second strike cues the keeper's response.",
			"The story and scripts are supplied here. For the local practice recordings described on later pages, use 48 kHz stereo PCM16 WAVs with the stated names and lengths. Use a writable private cache for listening and fresh output paths for exports.",
		},
		Adaptation: &workflowAdaptation{VisualAction: gateAction, Sound: gateSound},
		Examples: []workflowHelpExample{
			workflowPreview("Save the story and sketch two beats", "", `project.brief.update(title="The Gate at Élan", audience="Listeners new to the story", treatment="Keep the signal and response in two short scenes.", narrator="One quiet, deliberate keeper", sound="A gate hinge and a returning bell")
story = project.add_source("story", """`+gateAction+` Beyond it, a bell rings from Élan.
The bell rings again. The keeper answers.""")
opening = project.add_scene("01", title="At the gate", source=story)
opening.set_beat("The keeper opens the gate and hears the distant bell.")
opening.effect("hinge", id="gate", description="`+gateSound+`", duration_ms=120, at_ms=0)
answer = project.add_scene("02", title="The answer", source=story)
answer.set_beat("The bell returns and the keeper answers.")
report(opening.script.text)`, "adapt_change"),
			workflowApply("Keep the story and scene outline", "", "adapt_change"),
		},
	},
	{
		Topic: "cast", Usage: []string{"cue help cast"}, Previous: []string{"adapt"}, Next: []string{"pronounce"},
		Summary: "Create a voice card for each speaking role and choose a direction the performer can act.",
		Steps: []string{
			"The keeper is the only speaker here. Give the role a stable ID, a name and a playable direction. In a larger cast, audition the same passage to hear whether the speakers are easy to distinguish.",
			"For this exercise, put a non-silent 2,100 ms PCM16 WAV named voice.wav in the project. A quiet, steady synthetic signal works for compile practice. In production, audition a consented recording that represents the intended voice, then separately report permission for that exact file as a generation reference. A listening sample alone gives no generation permission.",
			"The apply example explicitly permits use of the practice reference. Compiling later is local. Provider submission is optional and is covered in money.",
		},
		Examples: []workflowHelpExample{
			workflowPreview("Cast the keeper and stage the practice reference", "", `voice = project.add_voice("keeper", name="Keeper", direction="Quiet and deliberate, as if listening between words")
voice.set_reference(files["reference"].audio)
project.set_strategy("integrated-scene@2")`, "cast_change", "reference=voice.wav"),
			workflowApply("Keep the keeper and permit this synthetic reference", "", "cast_change", "--permit-generation", "keeper"),
		},
	},
	{
		Topic: "pronounce", Usage: []string{"cue help pronounce"}, Previous: []string{"cast"}, Next: []string{"record"},
		Summary: "Give the performer a reading for names and repeating phrases before compiling the script.",
		Steps: []string{
			"Keep Élan as the canonical spelling in the story and script. Store ay-lahn as its spoken reading. For an expression with its own reading, enter the full phrase and keep it together across acting tags.",
			"Listen to the name in context when the performance is ready. If it is wrong, report the exact audio range so a later repair can be checked against it.",
		},
		Examples: []workflowHelpExample{
			workflowPreview("Set the reading for Élan", "", `project.glossary.set("Élan", "ay-lahn")`, "pronounce_change"),
			workflowApply("Use the same reading in both scenes", "", "pronounce_change"),
		},
	},
	{
		Topic: "record", Usage: []string{"cue help record", "cue help plan-recordings"}, Previous: []string{"pronounce"}, Next: []string{"review"},
		Summary: "Write to the project's recording strategy, compile the request locally, and bring in a performance to review.",
		Steps: []string{
			"This project uses integrated-scene@2, which records each scene as one performance. Give effects a label and an audible description. Use positive pause lengths and nonnegative starts in milliseconds. Explicit foreground starts must follow script order. A layered strategy instead compiles dialogue and sound jobs separately for placement in the scene mix.",
			"To set a dialogue start, write at Nms after the line ID and before the direction, as in @keeper #opening at 270ms (Low). Omit the start to clear it.",
			"Give the actor short, playable direction in the line heading or delivery. The strategy does not allow markup in the canonical spoken words. Bracketed acting tags belong in delivery and must preserve the words and punctuation.",
			"Inspect the compiled action and plan before recording. The second preview gives the correct cue order and shows the timing excerpt it replaced. Its before text illustrates a rejected script fragment.",
			"Put two 400 ms PCM16 WAVs named scene-01.wav and scene-02.wav in the project. For practice they can be two different quiet tones. In production record the written scenes and keep the exported WAVs as original takes. Import both performances and set an 80 ms join gap to work on later.",
		},
		Examples: []workflowHelpExample{
			workflowPreview("Write a correctly timed opening and inspect its compiled request", "", `scene = project.scene("01")
scene.set_script("""[effect hinge #gate 120ms at 0ms] `+gateSound+`
[pause 150ms #wait at 120ms]
@keeper #opening at 270ms (Low, with a breath before the name)
That's the bell from Élan.""")
report(production.compile(scene)[0].summary())`, "opening_change"),
			workflowApply("Keep the timed opening scene", "", "opening_change"),
			{
				Title:       "Correct the second bell's start time",
				Description: "The integrated strategy rejects a foreground start that goes backward in script order. Start the second strike at 400 ms so it follows the first at 200 ms.",
				Args: []string{"run", "-e", `scene = project.scene("02")
scene.set_script("""[effect bell #first-bell 120ms at 200ms] A single clear strike.
` + secondBellCue + `
@keeper #answer (Relieved)
I hear you, Élan.""")
report(production.compile(scene)[0].summary())
report(production.plan())`},
				Bind:       map[string]string{"answer_change": "changes.0.id"},
				Correction: &workflowCorrection{Before: reversedBellCue, After: secondBellCue},
			},
			workflowApply("Keep the corrected answer scene", "", "answer_change"),
			workflowPreview("Import the local performances and leave a gap at the join", "", `project.scene("01").add_take("performance", files["first"].audio, id="take-01")
project.scene("02").add_take("performance", files["second"].audio, id="take-02")
project.program.set_gap(before="02", ms=80)`, "record_change", "first=scene-01.wav", "second=scene-02.wav"),
			workflowApply("Keep the two practice takes and starting gap", "", "record_change"),
		},
	},
	{
		Topic: "review", Usage: []string{"cue help review", listenUsage, attestUsage}, Previous: []string{"record"}, Next: []string{"repair"},
		Summary: "Listen to an exact source and range before reporting what you heard.",
		Steps: []string{
			"Cue listen returns a WAV page at audio.url with an audio ID, source and range. Open the WAV in your player. Follow next_args for additional pages when the excerpt spans more than one.",
			"Report only what you played and heard. A check, render or export does not count as listening. Fetching the WAV alone also supplies no listening evidence.",
			"After playback, use the returned audio ID for cue attest heard and describe the sound in --note. The practice note assumes you heard the sample's steady tone. Use your own observation for other recordings.",
			"To withdraw a wrong report, pass the report ID to cue attest heard with --withdraw and a reason. This exercise withdraws the note so you can try reporting a different range.",
		},
		Examples: []workflowHelpExample{
			{Title: "Fetch the first 100 ms of the opening take for playback", Args: []string{"listen", "take:take-01", "--start", "0", "--end", "100"}, Bind: map[string]string{"opening_audio": "audio.id"}},
			{Title: "Report the tone after listening to it", Args: []string{"attest", "heard", "${opening_audio}", "--note", "I heard the steady practice tone in this excerpt."}, Bind: map[string]string{"opening_report": "report.id"}},
			{Title: "Withdraw the report using its ID", Args: []string{"attest", "heard", "${opening_report}", "--withdraw", "--reason", "Withdraw the practice report before reviewing another range."}},
		},
	},
	{
		Topic: "repair", Usage: []string{"cue help repair", "cue help scene.add_issue", "cue help issue.verify"}, Previous: []string{"review"}, Next: []string{"mix"},
		Summary: "Choose the smallest repair that addresses the heard problem, then play the changed range.",
		Steps: []string{
			"For a production issue, record the expected and observed sound and the exact source range with scene.add_issue. Use the current editorial policy to choose among the offered remedies. Try a local trim for excess lead-in, an alternate take for a delivery problem, or a retake if the words or performance need to change.",
			"The practice edit trims 10 ms from the start of scene 01 and keeps the original take. Play the before and after excerpts returned by the preview before applying. In a real repair, verify the issue against the newly heard audio before moving on.",
		},
		Examples: []workflowHelpExample{
			workflowPreview("Preview a short trim and compare the opening", "", `scene = project.scene("01")
before = scene.edit.audio
after = before.clip(10, 400)
scene.set_edit(after)
listen(review.compare(before, after, start_ms=0, end_ms=100), label="Opening before and after trim")`, "repair_change"),
			workflowApply("Keep the shorter practice opening", "", "repair_change"),
		},
	},
	{
		Topic: "mix", Usage: []string{"cue help mix", "cue help place-sounds"}, Previous: []string{"repair"}, Next: []string{"layers"},
		Summary: "Balance the scene against the dialogue, and retain the sounds needed for the program mix.",
		Steps: []string{
			"Play the scene mix and listen for intelligible words, abrupt level changes and effects that mask the voice. Adjust placement gain for individual sounds and a scene envelope for the dry performance. Listen at the join once the scenes are assembled.",
			"Put a 120 ms bell.wav and an 80 ms closing.wav in the project, both non-silent PCM16 WAVs. A tap and a short knock work as practice clips. Retain them as separate sounds so assembly can place them without changing the original recordings.",
		},
		Examples: []workflowHelpExample{
			{Title: "Check the scene's levels before adding program sounds", Args: []string{"check", "scene:01"}},
			workflowPreview("Retain the bell and closing sound", "", `project.add_sound("bell", files["bell"].audio)
project.add_sound("closing", files["closing"].audio)`, "sounds_change", "bell=bell.wav", "closing=closing.wav"),
			workflowApply("Keep the sounds for program placement", "", "sounds_change"),
		},
	},
	{
		Topic: "layers", Usage: []string{"cue help layers", "cue help scene.track", "cue help scene.place"}, Previous: []string{"mix"}, Next: []string{"assemble"},
		Summary: "Keep dialogue, effects and ambience separate when you want independent timing and levels.",
		Steps: []string{
			"This optional example uses a separate empty project named layered. From lantern, run cue init layered, then run entries marked layered inside that directory. Put copies of the 400 ms scene-01.wav and 120 ms bell.wav there. Return to lantern for assemble.",
			"Use layered-scene@2 to keep a dialogue performance and independent sound jobs. A placement of scene.track can follow the selected recording for that job. The example uses a retained sound at 90 ms and lowers its gain by 8 dB. It can be revised without rerecording dialogue.",
			"Check the result, render stems, and listen to the full mix and any isolated track you need to balance.",
		},
		Examples: []workflowHelpExample{
			workflowPreview("Build a layered scene with a separate bell placement", "layered", `story = project.add_source("practice", "The keeper hears a bell.")
keeper = project.add_voice("keeper", name="Keeper", direction="Quiet and deliberate")
project.set_strategy("layered-scene@2")
scene = project.add_scene("01", title="The signal", source=story)
scene.set_beat("A bell draws the keeper's attention.")
scene.say(keeper, "I heard it.", id="opening")
scene.add_take("performance", files["dialogue"].audio, id="dialogue")
bell = project.add_sound("bell", files["bell"].audio)
scene.place(bell.audio, id="signal", at_ms=90, gain_db=-8)`, "layers_change", "dialogue=scene-01.wav", "bell=bell.wav"),
			workflowApply("Keep the dialogue and bell as separate layers", "layered", "layers_change"),
			{Title: "Render the mix and its stems", Project: "layered", Args: []string{"render", "scene:01", "--stems"}},
		},
	},
	{
		Topic: "assemble", Usage: []string{"cue help assemble", "cue help program.place", checkUsage, renderUsage, exportUsage},
		Previous: []string{"layers"}, Next: []string{"deliver"},
		Summary: "Set the chapter join, repeat a motif across the boundary, and render a master with explicit delivery settings.",
		Steps: []string{
			"Use the main project. The practice program needs scenes 01 and 02 with selected 400 ms takes, an 80 ms gap before scene 02, a 120 ms sound named bell and an 80 ms sound named closing. The record and mix examples supply these inputs. The trim in repair also works with this arrangement.",
			"Replace the gap with a 40 ms overlap. Lower a passage in scene 01 and place the bell near the opening and again 60 ms before scene 02, so the second bell crosses the chapter change. Anchor the closing clip at the end of scene 02.",
			"Check the chapter ranges, placements and peak. Render the checked version, then export that exact render to the fresh path assembly.wav.",
		},
		Examples: []workflowHelpExample{
			workflowPreview("Repair the join and set the program mix", "", `program = project.program
opening = project.scene("01")
answer = project.scene("02")
bell = project.sound("bell").audio
program.clear_join("01", "02")
program.overlap("01", "02", ms=40)
opening.add_envelope(id="opening-level", start_ms=30, end_ms=200, gain_db=-5)
program.place(bell, id="opening-bell", at_ms=100, gain_db=-6)
program.place(bell, id="crossing-bell", before=answer, offset_ms=-60, gain_db=-9)
program.place(project.sound("closing").audio, id="coda", after=answer)
program.set_delivery(gain_db=-3, peak=-2)`, "assemble_change"),
			workflowApply("Keep the repaired join, levels and delivery settings", "", "assemble_change"),
			{Title: "Check chapter timing and program levels", Args: []string{"check", "program"}},
			{Title: "Retain the checked program master", Args: []string{"render", "program"}, Bind: map[string]string{"master": "ref"}},
			{Title: "Export a WAV copy of that master", Args: []string{"export", "${master}", "assembly.wav"}},
		},
	},
	{
		Topic: "deliver", Usage: []string{"cue render program", "cue help project.publish", "cue help project.delivery_report", exportUsage},
		Previous: []string{"assemble"}, Next: []string{"money", "policy"},
		Summary: "Review the stored master, publish that exact render, report the producer's decision, and export the delivery.",
		Steps: []string{
			"Play the stored program including the opening, join and tail. Review the voice, scripts, selected takes and scene mixes. The sample approvals below exercise the delegated policy on practice material. Record only decisions that were made on the versions reviewed.",
			"Publication needs current scene approvals and resolved issues. Stage publication of the stored master and apply it to retain an exact delivery reference. If the content changes first, check and render the new revision.",
			"Use the delivery reference when reporting the producer's approval or revision request and when exporting the final WAV. Use the approval example after the producer has accepted this master.",
		},
		Examples: []workflowHelpExample{
			{Title: "Get the stored master for playback", Args: []string{"listen", "${master}"}},
			workflowPreview("Record the reviewed voice, scripts and takes", "", `for ref in ["voice:keeper", "script:01", "script:02", "take:take-01", "take:take-02"]:
    project.decide(ref, "approve", "Reviewed the synthetic practice input.")`, "inputs_approval"),
			workflowApply("Keep the practice input approvals", "", "inputs_approval"),
			workflowPreview("Record the reviewed scene approvals", "", `for ref in ["scene:01", "scene:02"]:
    project.decide(ref, "approve", "Reviewed the practice scene mix.")`, "scenes_approval"),
			workflowApply("Keep the practice scene approvals", "", "scenes_approval"),
			{
				Title: "Stage publication of the exact stored master",
				Args: []string{"run", "-e", `master = [render for render in project.renders if render.ref == "${master}"][0]
report(project.publish(master))`},
				Bind: map[string]string{"publish_change": "changes.0.id", "delivery": "reports.0.ref"},
			},
			workflowApply("Publish the reviewed practice master", "", "publish_change"),
			{Title: "Record the producer's reported acceptance", Args: []string{"attest", "decision", "${delivery}", "approve", "--reason", "The producer accepted this exact practice master."}},
			{Title: "Export the published delivery", Args: []string{"export", "${delivery}", "delivery.wav"}},
		},
	},
	{
		Topic: "money", Usage: []string{budgetUsage, grantUsage, submitUsage}, Previous: []string{"deliver"}, Next: []string{"policy"},
		Summary: "Plan the cost and freeze the exact requests before asking for spending authority.",
		Steps: []string{
			"All story-to-delivery steps work offline with local recordings. This optional paid route shows how to obtain a provider recording. From lantern, create a separate empty project with cue init paid. Copy voice.wav into paid and run entries marked paid there.",
			"Plan and order preparation are local. An order freezes its requests, estimate and reserve in whole USD micros. Check spending headroom with cue budget. Compare the exact order and reserve with the producer's authorization, then record the authorized project limit with cue budget and the order-specific authorization with cue grant, using the order ID and the approved amount in --reserve.",
			"An estimate is a forecast. Budget limits, active holds, confirmed charges and grants control how funds are accounted for. A grant may expire, so check it before submitting. Skip the optional submit unless all its listed requirements are in place.",
		},
		Examples: []workflowHelpExample{
			{Title: "Inspect the main project's budget without changing it", Args: []string{"budget"}},
			workflowPreview("Set up a single practice recording in the paid project", "paid", `story = project.add_source("practice", "The keeper waits at the gate.")
keeper = project.add_voice("keeper", name="Keeper", direction="Quiet and deliberate")
keeper.set_reference(files["reference"].audio)
project.set_strategy("integrated-scene@2")
scene = project.add_scene("01", title="At the gate", source=story)
scene.set_beat("The keeper waits for an answer.")
scene.say(keeper, "I can wait.", id="opening")`, "paid_change", "reference=voice.wav"),
			workflowApply("Keep the practice scene and permit its synthetic reference", "paid", "paid_change", "--permit-generation", "keeper"),
			{
				Title:   "Freeze one priced recording request without submitting it",
				Project: "paid",
				Args:    []string{"run", "-e", `report(production.order(production.compile(project.scene("01")), label="Keeper practice recording").summary())`},
				Bind:    map[string]string{"order": "reports.0.id"},
			},
			{
				Title:   "Optional paid OpenRouter submission",
				Project: "paid",
				Args:    []string{"submit", "${order}"},
				Requires: []string{
					"OPENROUTER_API_KEY for the account that will be charged.",
					"An active spending grant for this exact order with sufficient budget and reserve.",
					"Provider network access to OpenRouter.",
				},
			},
		},
	},
	{
		Topic: "policy", Usage: []string{"cue help policy", "cue help attest decision"}, Previous: []string{"money", "deliver"}, Next: []string{"automate"},
		Summary: "Identify who chooses the remedy, who can apply an edit, what can be spent and who accepted the result.",
		Steps: []string{
			"To choose a remedy under delegated policy, the agent may select a reversible local correction. For significant creative changes or additional spend under delegated policy, the producer must choose the remedy.",
			"Under consultative policy, the producer chooses the remedy. Under autonomous policy, the agent may choose remedies within the brief. A remedy requiring additional spend still needs the producer's choice.",
			"To apply an edit, inspect the saved preview and its needs, obtain any required producer choice, and use cue apply with the change ID and reason. A choice on an issue or saved change records a decision. Apply commits the authorized edits.",
			"To spend, check the budget and get a grant for the exact prepared order. An editorial choice or approval gives no spending authority.",
			"For acceptance, inspect project.decisions for the reported actor, verdict and revision. The producer reports approval or a revision request for the exact published delivery with cue attest decision. In consultative policy, the producer also reports approvals of the inputs and scene mixes.",
			"A script can never grant spending authority, spend, apply a saved edit, authenticate a producer, or impersonate one. It can stage edits and report its own allowed decisions.",
		},
		Examples: []workflowHelpExample{
			{Title: "Inspect the current policy and recommended action", Args: []string{"next"}},
			{Title: "Read the decision ledger", Args: []string{"eval", "project.decisions"}},
		},
	},
	{
		Topic: "automate", Usage: []string{"cue help automate", "cue help recipes"}, Previous: []string{"policy"}, Next: []string{"recipes"},
		Summary: "Use scripts and saved recipes for repeatable production work and inspect the result at each step.",
		Steps: []string{
			"Read cue next to find the current action and verify its arguments and prerequisites. Use eval for inspection and run for reports, excerpts and saved previews. Review the change and any required choice before applying it with a reason.",
			"Read the recipe's help for its named arguments, then pass each --arg as a literal name=value. The join recipe returns excerpts for internal joins in a scene edit. A continuous trim can leave that list empty.",
			"Keep provider credentials in the environment of an authorized submission. Leave listening, producer decisions and spending authorization with the people who perform them.",
		},
		Examples: []workflowHelpExample{
			{Title: "Read the join recipe's argument schema", Args: []string{"help", "@builtin/review-joins"}},
			{Title: "Check for joins in the saved opening edit", Args: []string{"run", "@builtin/review-joins", "--arg", "scene=01"}},
		},
	},
}
