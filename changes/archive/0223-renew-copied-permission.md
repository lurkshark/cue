---
bases:
    CUE-653: 1707b8d6
module: cue
phase: applied
run: 20270102T060835-f13c572ec57a051115bea6ac
---

## Motivation

A performer allows one production to send a recording of their voice to a provider. Today a copy made with `cue init --from` inherits that permission, and withdrawing it in the original doesn't reach the copy. The performer's voice could then be used in a production nobody asked them about.

## Interface

A copy keeps each voice's generation reference and every recording made with it. `voice.generation_ref.permitted` is false until the permission is given in the copy. To give it, set the same recording again and apply with `--permit-generation VOICE`. Setting it again does stage a change in this case, although the recording is the same.

Until then the plan shows the affected jobs as `blocked` and names the voice, and `cue next` leads to the permission when a recording needs it. Recorded jobs still match their requests, and approvals stay in force. Both stay so after the permission is given for the same recording.

A backup is the same project, so it keeps its permissions.

## Added

### CUE-685
In a copy, an order or an audition that would send a voice's recording MUST fail with `GENERATION_PERMISSION_REQUIRED` and name the voice, until the producer permits that recording in the copy. A permission that the original gives or withdraws later never reaches the copy.

### CUE-686
A copy MUST keep each generation reference, and the recordings and approvals that depend on it stay current. Permitting the same recording in the copy changes none of them.

## Modified

### CUE-653
A copy MUST NOT carry over the budget, grants, open orders, holds, charges, unapplied changes or any permission to send a voice's recording. If the original has unsettled parts, the result lists them as staying there, and it lists the voices that need a new permission. An existing path fails, and no partial copy is left.

## Removed

## Decisions

- @spec(CUE-685) Permission to send a voice's recording belongs to one project. A copy is a different production and asks again.
- A copied permission or withdrawal identifies the project that recorded it in `origin_project`. Further copies retain that project ID in history.

## Notes

The producer decided this after the review of `395386e`. There, `removeInheritedWork` in `packages/cue/internal/project/duplicate.go` leaves the table `voice_generation_events`, whose latest entry is the permission.

Keep the history of permissions and withdrawals readable in the copy, marked as coming from the original. The digest of a request must not depend on the permission, or every recorded scene would look out of date.

Copy a project with a permitted reference, a recorded scene and an approval. Check the plan, `scene.stale` and `cue next`, try `production.order`, a line test and applying a change with an old permission, then permit the recording and order offline. Copy the copy, withdraw the permission in the original, and repeat the order in the copy. A reference that was already withdrawn stays withdrawn.

- Fail-first with `CGO_ENABLED=0`, provider keys unset, and `go test ./packages/cue/evals -run 'Test_CUE_(653|685|686)_' -count=1`.
  - CUE-653 copied both voices without listing either for renewal and kept the caller's permission and withdrawal history without marking its origin.
  - CUE-685 planned the unrecorded job as `record`, offered to prepare an order, and accepted both a scene order and a line test before local permission. The second-generation copy also accepted a scene order.
  - CUE-686 preserved the request match initially, but renewing the same recording made the voice and scene approvals stale. The public `generation_ref.permitted` property was also missing.
- Existing copy, backup, voice reference, and approval evals passed in the focused baseline run. The earlier copy fixtures do not send a reference and need no setup changes.
- These cases run through `cue.RunWith` and existing commands. Implementation can add the behavior in `internal/project`, `internal/scripthost`, and `internal/command` without changing the Go facade.

- Implementation keeps inherited reference metadata available for matching recorded takes. A local renewal records a new permission event while preserving the reference revision used for approvals.
- The focused copy, permission, and approval evals passed. Related reference, order, playback evidence, storage, and audio repair evals also passed with provider keys unset and `CGO_ENABLED=0`.
- Fireweed quick verification passed with existing eval-count warnings.

## Provenance

- evals 2027-01-02T06:15:32.498652293Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1384 failing=10 passing=1374
- audit 2027-01-02T06:16:33.529234737Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T06:26:15.791916262Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1384 failing=0 passing=1384

## Audit

No findings; checked CUE-685, CUE-686, CUE-653
