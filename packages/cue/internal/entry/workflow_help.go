package entry

var workflowHelp = helpEntry{
	Topic: "workflows",
	Usage: []string{"cue help workflows"},
	Description: `Start in a project with cue next. The example commands use literal sample values. The sample production has scene 01, a directed dialogue cue opening containing "river gate", and a sound cue bell. The timing example assumes an imported performance that runs past 1920 ms. The term quote assumes opening is cast with a permitted generation reference. The layered and program examples assume selected recordings and a mix ready for assembly. In other commands, replace placeholders such as SCENE, ID, or <file> with values from your project. Use cue help TOPIC for the accepted forms.

A task covering many scenes or one you will repeat can be a script. Use cue eval for read-only questions, cue run for previews and edits, and cue api to find available operations. Scripts cannot place an order, grant spending or permission, or approve work.

Adaptation starts with the brief, source, and scene context. See cue help adapt for fidelity, duration, casting roles, and audible action.
Casting starts with a dry audition quote for one directed line. See cue help cast and cue help reference for listening and attachment permission.
For an optional term quote, listen to existing evidence with cue compare --term "river gate" and use cue test-line if a reading still needs a test.
For paired timing, use cue review with both raw positions in milliseconds. Pass the returned plan array on stdin to cue listen --batch - to hear the two events in context.
Before revising direction for a retake, name the current performance with cue takes --keep. Use cue takes 01 --compare before-retake to hear it later.
When you hear a defect, follow issue_report.issue_args from playback. Reopen the report with cue issues ID, compare remedies, and record the choice with cue decide issue:ID. Pass the returned issue_version with --revision.
For a correction, use cue api examples.repair for a private audition and cue proposals for saved comparisons. Audition the chosen repair in context and record the outcome with cue verify.
Follow cue help assemble to edit two scenes, place a bell across the chapter change and verify the finished WAV.
For layered assembly, use cue suggest to draft a mix, then cue mix-check and cue audition with the saved draft. Check the assembled program before rendering.
For publication, get the master ref from cue render program. After issue verification and scene approvals, pass that ref to cue publish. Use cue help publish for the command shape.
For billing recovery, inspect cue jobs and cue budget. Use the retained job ref with cue recover for interrupted local delivery. Reconcile an unsettled OpenRouter job with cue sync-cost, or use cue charge after verifying the provider's actual charge when manual settlement is required.

Editorial policy and the recorded brief govern who can choose a remedy. Delegated allows reversible local choices and requires the producer for significant changes or additional spending. Consultative requires the producer for every remedy. Autonomous allows choices within the brief.
Commit authority depends on host capabilities and the caller's execution mode. Preview supports private auditions.
A purchase requires an applicable spending grant for the exact request and permitted attachments, plus available budget. A quote only describes the proposed work.
A separate approval records who accepted the result and ties that decision to the exact revision and target.`,
	Examples: []string{
		"cue context 01",
		`cue cast 01 opening "Low and measured, with clear consonants"`,
		`cue test-line 01 opening --term "river gate"`,
		"cue review 01 --timing bell opening --sound-ms 1400 --line-ms 1920",
		`cue takes 01 --keep before-retake current --reason "Preserve this performance before revising direction."`,
		"cue issues",
		"cue proposals",
		"cue suggest 01",
		"cue program --check",
		"cue jobs",
		"cue budget",
	},
}

var assemblyHelp = helpEntry{
	Topic: "assemble",
	Usage: []string{"cue help assemble"},
	Description: `Use a fresh integrated practice project with ready scenes 01 and 02 in that order and no chapter gap. Select a synthetic performance WAV at least three seconds long in each scene. Save a 320 ms synthetic strike with cue sound bell bell.wav. Use steady, audible recordings with some headroom.

Run cue api examples.assembly and save the decoded stdin string from its example as assembly.star. Preview the script and listen to the three windows. The first two compare a 200 ms cut with the original. A 10 ms crossfade joins the cut. The third lets you hear the second bell carry into scene 02, which plays 2 dB quieter. An integrated recording is a single mix. To lower speech or music separately, use a layered scene.

Applying replaces the two scene edits and program placements. Check and render at -16 LUFS with a -1 dBTP ceiling. Replace <render-ref> with the ref from render and <output.wav> with a fresh path. Compare the preview's master digest with the check, render and exported file. The cold audit rebuilds the saved master independently. This walkthrough does not publish the program or record the producer's acceptance. Those are separate decisions.

For scene levels and fades in an integrated scene, stage the current dry edit with s.set_edit(s.edit.audio.gain(-2).fade(0, 150)) in a script, where s is the scene. Apply those scene edits first, then run cue program --check to read the updated chapter dry_digest values.

To play music under a scene change, import an audible music file with cue sound bridge bridge.wav. In a new script, read the current program edit with p = project.program and edit = p.edit(). Set edit["dry_pins"]["02"] to the dry_digest for the incoming chapter 02. Append {"id": "bridge-music", "sound_id": "bridge", "chapter": "02", "offset_ms": -100} to edit["placements"] and call p.set_edit(edit). The music starts 100 ms before scene 02. Use a file long enough to carry across the change.

To add a closing sound that extends the program past the last scene, pin the last chapter and add a finish-relative placement. When scene 02 is last and pinned, append {"id": "closing-bell", "sound_id": "bell", "chapter": "02", "anchor": "finish", "offset_ms": 950} to edit["placements"] and call p.set_edit(edit). For a silent tail, import and use a closing sound file that ends in silence. Leave that silence in the placement.`,
	Examples: []string{
		"cue api examples.assembly",
		"cue run assembly.star",
		`cue run --apply --key assemble-01 --reason "Join the cut and carry the bell into scene 02" assembly.star`,
		"cue check program --loudness -16 --true-peak -1",
		"cue render program --loudness -16 --true-peak -1",
		`cue export "<render-ref>" "<output.wav>"`,
		"cue check program --audit --cold",
	},
}
