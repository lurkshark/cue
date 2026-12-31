---
module: cue
---

## Motivation

An agent works on its own within limits the producer sets. The agent's decisions belong in its scripts, and the producer's are reported with a command. Neither should need a token or an actor flag, because the way a decision is recorded already says whose it is.

## Interface

- `project.decide(target, verdict, reason)` with the verdict `approve`, `revise` or `note`.
- `cue attest decision TARGET VERDICT --reason TEXT [--revision REV]` records the producer's decision. `TARGET` is `voice:ID`, `script:SCENE`, `take:ID`, `scene:ID`, a change ID, or the policy as `policy delegated|consultative|autonomous`.
- `project.approvals`, `project.decisions` and `scene.stale`. `history()` on any target returns its edits and decisions in order, each with a `kind`.

## Added

### new:was-cue-008
The policy MUST be `delegated` until the producer chooses another. Only `cue attest decision policy MODE --reason TEXT` changes it. A new policy keeps all work and earlier decisions.

### new:was-cue-054
An approval MUST cover exactly one target in its current version. A target that is incomplete, damaged, or waiting for something it depends on can't be approved, and the error names what is missing.

### new:was-cue-055
A decision MUST keep its target, version, verdict, reason, time and whether the agent made it or reported it for the producer. A reported decision is never described as authenticated. A note leaves an earlier approval in force.

### new:was-cue-056
When something an approval covered changes, that approval MUST become stale and stay in the history. Approvals of unaffected voices, scenes and recordings stay in force.

### new:was-cue-106
`project.decide` MUST take one target and its own reason. It fails for a target that the same change edits. A script can't record a producer's decision, change the policy, or permit a purchase.

### new:was-cue-260
Under the consultative policy, a change that edits a scene with a selected take MUST list the producer's choice in `needs`. That covers its script, edit, mix, placements, selected take and retirement, and the voices, readings and strategy it uses. Applying it without that choice fails with `RUN_AUTHORITY_REQUIRED`. `cue apply` uses the policy in force at that time.

### new:was-cue-261
The producer's choice MUST be either `choose` on that change or `revise` on the scene, script or voice in question. A `revise` covers later edits to its target until one of them is applied. An agent's decision never counts.

### new:was-cue-263
Under the consultative policy, these MUST need no choice: work on scenes without a selected take, new scenes, voices and sounds, the brief, the first take of a job, and restoring a scene.

### new:decision-raced
If an approval, a `revise` or a remedy for something that a change edits or decides was recorded after the run, `cue apply` MUST fail with `STALE_CHANGE` and name it. A note doesn't block it. Neither does a producer's `choose` on that change, or a producer's `revise` that gives the choice it needs.

### new:whose-approval-counts
Under the delegated and autonomous policies, approvals by the agent MUST count for voices, scripts, takes and scenes. Under the consultative policy only the producer's count, and the agent can record just `note` and `revise`. A decision about a delivery is always the producer's.

### new:stale-scene
`scene.stale` MUST be true exactly when an earlier approval of the scene, its script, its takes or its voices no longer covers the current version.

### new:decision-revision
`cue attest decision` MUST accept `--revision REV`, the project revision that the producer reviewed. If the target or a decision about it has changed since, it fails with `STALE_DECISION` and records nothing. Commands that Cue suggests for a producer's decision include it. The result always names the version that the decision covers.

## Modified

## Removed

## Decisions

- A scene can be approved only when its script, the voices it uses and its required selected takes are approved and every required recording is usable.

- Check a scene's upstream approvals when its approval commits. Later upstream decisions leave the scene approval valid while the scene's own inputs stay the same.

- A take approval covers the original recording and the script inputs for its job. The approval of a layered sound follows its own cue, so dialogue changes don't affect it.

- A voice approval covers its card, listening samples and latest generation permission. Changing the samples can make voice and scene approvals stale but preserves take approvals.

- Under consultative policy, a change with no net content edits can be applied without a producer's choice.

- Check the current cast and selected recordings inside the write transaction. A note never changes the last verdict, and a choice to retake applies only to the script and take it was made for.

## Notes

A change lists each decision with its target, its reason, what has been heard of the target and what still blocks it, so that the agent sees that before it applies the change.
