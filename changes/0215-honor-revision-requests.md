---
bases:
    CUE-518: cb3dc882
module: cue
---

## Motivation

A producer listens to a script and asks for a revision. Under the default policy the agent can approve that same script a moment later without changing anything, and the producer's request disappears from the list of open work.

## Interface

After a producer's `revise`, `project.decide` refuses the agent's approval of that target with `APPROVAL_BLOCKED` while the target is still the version the producer saw. The error names the decision. Once the target has changed, the agent can approve the new version. The producer can approve at any time, with or without a change. A note is always possible.

## Added

## Modified

### CUE-518
Under the delegated and autonomous policies, approvals by the agent MUST count for voices, scripts, takes and scenes, except for the version on which the producer last asked to `revise`. Approving that version fails with `APPROVAL_BLOCKED`. Under the consultative policy only the producer's count, and the agent can record just `note` and `revise`. A decision about a delivery is always the producer's.

## Removed

## Decisions

- @spec(CUE-518) A producer's request to revise outranks the agent's own judgment under every policy. Going back to the version the producer saw brings the request back.

## Notes

The producer decided this after the review of `395386e`, where `project.decide("script:01", "approve", ...)` applies immediately after the producer's `revise` and counts.

Cover a voice, a script, a take and a scene, under the delegated and the autonomous policy. Change the target and approve it, change it back and try again, and repeat the check in `cue apply` when the request arrives after the run (CUE-517). A `revise` on a scene's script also keeps the scene from being approved, because the scene waits for its script. The agent's own `revise` doesn't block its later approval.
