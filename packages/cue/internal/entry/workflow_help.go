package entry

var workflowHelp = helpEntry{
	Topic: "workflows",
	Usage: []string{"cue help workflows"},
	Description: `Start in a project with cue next. The example commands use literal sample values. The sample production has scene 01, a directed dialogue cue opening containing "river gate", and a sound cue bell. The timing example assumes an imported performance that runs past 1920 ms. The term quote assumes opening is cast with a permitted generation reference. The layered and program examples assume selected recordings and a mix ready for assembly. In other commands, replace placeholders such as SCENE, ID, or <file> with values from your project. Use cue help TOPIC for the accepted forms.

Adaptation starts with the brief, source, and scene context. See cue help adapt for fidelity, duration, casting roles, and audible action.
Casting starts with a dry audition quote for one directed line. See cue help cast and cue help reference for listening and attachment permission.
For an optional term quote, listen to existing evidence with cue compare --term "river gate" and use cue test-line if a reading still needs a test.
For paired timing, use cue review with both raw positions in milliseconds. Pass the returned plan array on stdin to cue listen --batch - to hear the two events in context.
Before revising direction for a retake, name the current performance with cue takes --keep. Use cue takes 01 --compare before-retake to hear it later.
When you hear a defect, follow issue_report.issue_args from playback. Reopen the report with cue issues ID, compare remedies, and record the choice with cue decide issue:ID. Pass the returned issue_version with --revision.
For a correction, use cue api examples.repair for a private audition and cue proposals for saved comparisons. Audition the chosen repair in context and record the outcome with cue verify.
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
