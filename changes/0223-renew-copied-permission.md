---
bases:
    CUE-653: 1707b8d6
module: cue
---

## Motivation

A performer allows one production to send a recording of their voice to a provider. Today a copy made with `cue init --from` inherits that permission, and withdrawing it in the original doesn't reach the copy. The performer's voice could then be used in a production nobody asked them about.

## Interface

A copy keeps each voice's generation reference and every recording made with it. `voice.generation_ref.permitted` is false until the permission is given in the copy. To give it, set the same recording again and apply with `--permit-generation VOICE`. Setting it again does stage a change in this case, although the recording is the same.

Until then the plan shows the affected jobs as `blocked` and names the voice, and `cue next` leads to the permission when a recording needs it. Recorded jobs still match their requests, and approvals stay in force. Both stay so after the permission is given for the same recording.

A backup is the same project, so it keeps its permissions.

## Added

### new:ask-copied-permission
In a copy, an order or an audition that would send a voice's recording MUST fail with `GENERATION_PERMISSION_REQUIRED` and name the voice, until the producer permits that recording in the copy. A permission that the original gives or withdraws later never reaches the copy.

### new:keep-copied-reference
A copy MUST keep each generation reference, and the recordings and approvals that depend on it stay current. Permitting the same recording in the copy changes none of them.

## Modified

### CUE-653
A copy MUST NOT carry over the budget, grants, open orders, holds, charges, unapplied changes or any permission to send a voice's recording. If the original has unsettled parts, the result lists them as staying there, and it lists the voices that need a new permission. An existing path fails, and no partial copy is left.

## Removed

## Decisions

- @spec(new:ask-copied-permission) Permission to send a voice's recording belongs to one project. A copy is a different production and asks again.

## Notes

The producer decided this after the review of `395386e`. There, `removeInheritedWork` in `packages/cue/internal/project/duplicate.go` leaves the table `voice_generation_events`, whose latest entry is the permission.

Keep the history of permissions and withdrawals readable in the copy, marked as coming from the original. The digest of a request must not depend on the permission, or every recorded scene would look out of date.

Copy a project with a permitted reference, a recorded scene and an approval. Check the plan, `scene.stale` and `cue next`, try `production.order`, a line test and applying a change with an old permission, then permit the recording and order offline. Copy the copy, withdraw the permission in the original, and repeat the order in the copy. A reference that was already withdrawn stays withdrawn.
