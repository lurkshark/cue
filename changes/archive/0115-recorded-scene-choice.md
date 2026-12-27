---
bases:
    CUE-077: 8e7b4579
module: cue
phase: applied
run: 20261227T225115-488813b6ebd8225c66a4e6c3
---

## Motivation

A producer who picks consultative mode expects to choose every change to a scene they have heard. `SYSTEM.md` says that once a scene has been recorded, this covers every content edit to it, whichever command or script makes the edit.

Today the answer depends on the route. For a recorded scene in consultative mode, `cue import scene`, `cue import voice`, `cue terms --apply`, `cue takes --select` and `cue retire` all save without a producer choice. Scripts have the opposite problem. They refuse every document edit, even adding a new scene, and nothing the producer decides lets the edit through.

## Interface

A scene is recorded when it is active and has a selected recording for any of its jobs.

The producer's choice uses the existing command:

`cue decide scene:ID TOKEN revise --actor producer --reason TEXT`

`RUN_AUTHORITY_REQUIRED`: the edit needs a producer choice. `error.subject` is the scene, and the hint gives the `decide` target to use. Commands now return this code as well as scripts.

Repairs to performance audio, sound placement and the program keep their existing rule, which needs the producer's choice on an issue. Permission to send a voice reference to a provider also stays separate. Delegated and autonomous modes do not change.

## Added

### CUE-260
Under consultative policy, a command or script MUST refuse with `RUN_AUTHORITY_REQUIRED`, and change nothing, when it would do any of these without the producer's choice: change a recorded scene's document, a voice card it uses, its spoken readings or its strategy, replace its selected recording, or retire it. One edit that affects several recorded scenes needs a choice covering each of them.

### CUE-261
The producer's choice is a current `revise` decision recorded with `--actor producer`. On `scene:ID` it MUST cover any edit to that scene. On `script:ID` it covers that scene's document and spoken readings. On `voice:ID` it covers that voice card in every scene. An agent's decision never counts. A decision stops counting once an edit changes what it was recorded against.

### CUE-262
A producer's `regenerate` choice on an issue MUST also cover selecting its replacement recording, and switching back to the original, without a separate `revise` decision. Selecting any other recording, or editing the scene's document or voice cards for the retake, still needs one.

### CUE-263
Under consultative policy, commands and scripts MUST save these without a producer choice: edits to a scene with no selected recording, new scenes, voice cards and sounds, brief and title edits, voice cards that no recorded scene uses, the first recording selected for a job, and restoring a retired scene.

## Modified

### CUE-077
Require a nonblank key and reason for --apply. Direct apply MUST validate and atomically commit all permitted changes with actor, reason, prior and resulting revisions and a receipt. A read-only or no-op execution cannot advance content. A late error, changed base or lost authority MUST leave no partial update and identify the conflict. Under consultative policy, authority is lost only for an edit that needs a producer choice it does not have.

## Removed

## Decisions

- Check the current cast and selected recordings in the write transaction. Notes leave the last verdict in force. A retake choice applies to the bound pair, including a named restoration when the original has a different script.

## Notes

Needs the change that moves scene and voice commands onto the save path that scripts use. Check the choice inside the write transaction, before the first write, so a policy change or a new decision during a run counts.

CUE-077 changes because its eval expects consultative mode to refuse a scripted edit to a scene that was never recorded. That eval needs a recorded scene.

The decision ledger already does most of this. A `revise` decision is tied to the target's exact inputs, so it goes stale when the edit lands. In a scratch version, a second edit on the same decision was refused with no extra bookkeeping. `ApprovalStatus` does not expose who made the current decision, so read the actor of the latest decision that is not a note.

With this rule in place, a scratch version passes every existing eval except the CUE-077 case above.

Restoring is exempt because `cue status` gives no decision token for a retired scene, and restoring brings back only what the producer already heard.

`cue answer strategy` records the producer's own answer and does not change the strategy of a production that is already set up. Only `project.set_strategy` does that.

After a `regenerate` choice, `cue next` asks for revised direction. Under consultative policy, that guidance should mention the `revise` decision, so the agent asks the producer for both at once.

A proposal can include these edits. `ApplyProposal` already runs the same authority check as a direct apply.

Update the help for `decide`, `import scene`, `import voice`, `terms`, `takes` and `retire`.

- Focused CUE-077 and CUE-260 through CUE-263 cases show command writes without a producer choice and blanket script refusals even for unrecorded work. The interleaved test now stages an edit to a recorded scene. The retake fixture names the newly selected performance with the current selector before restoring the original.
- Use the working copy and approval view in internal/project, the glossary and recording switch transactions, and internal/entry diagnostics, help and handoff.
## Audit

No findings; checked CUE-077, CUE-260, CUE-261, CUE-262, CUE-263
## Provenance

- evals 2026-12-27T22:54:14.59431403Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1608 failing=15 passing=1593
- audit 2026-12-27T22:54:33.504619262Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T22:58:06.729310023Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1608 failing=0 passing=1608

