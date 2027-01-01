---
module: cue
phase: applied
run: 20270101T050105-dc6b91fb8a80176bec967a76
---

## Motivation

An agent works on its own within limits the producer sets. The agent's decisions belong in its scripts, and the producer's are reported with a command. Neither should need a token or an actor flag, because the way a decision is recorded already says whose it is.

## Interface

- `project.decide(target, verdict, reason)` with the verdict `approve`, `revise` or `note`.
- `cue attest decision TARGET VERDICT --reason TEXT [--revision REV]` records the producer's decision. `TARGET` is `voice:ID`, `script:SCENE`, `take:ID`, `scene:ID`, a change ID, or the policy as `policy delegated|consultative|autonomous`.
- `project.approvals`, `project.decisions` and `scene.stale`. `history()` on any target returns its edits and decisions in order, each with a `kind`.

## Added

### CUE-509
The policy MUST be `delegated` until the producer chooses another. Only `cue attest decision policy MODE --reason TEXT` changes it. A new policy keeps all work and earlier decisions.

### CUE-510
An approval MUST cover exactly one target in its current version. A target that is incomplete, damaged, or waiting for something it depends on can't be approved, and the error names what is missing.

### CUE-511
A decision MUST keep its target, version, verdict, reason, time and whether the agent made it or reported it for the producer. A reported decision is never described as authenticated. A note leaves an earlier approval in force.

### CUE-512
When something an approval covered changes, that approval MUST become stale and stay in the history. Approvals of unaffected voices, scenes and recordings stay in force.

### CUE-513
`project.decide` MUST take one target and its own reason. It fails for a target that the same change edits. A script can't record a producer's decision, change the policy, or permit a purchase.

### CUE-514
Under the consultative policy, a change that edits a scene with a selected take MUST list the producer's choice in `needs`. That covers its script, edit, mix, placements, selected take and retirement, and the voices, readings and strategy it uses. Applying it without that choice fails with `RUN_AUTHORITY_REQUIRED`. `cue apply` uses the policy in force at that time.

### CUE-515
The producer's choice MUST be either `choose` on that change or `revise` on the scene, script or voice in question. A `revise` covers later edits to its target until one of them is applied. An agent's decision never counts.

### CUE-516
Under the consultative policy, these MUST need no choice: work on scenes without a selected take, new scenes, voices and sounds, the brief, the first take of a job, and restoring a scene.

### CUE-517
If an approval, a `revise` or a remedy for something that a change edits or decides was recorded after the run, `cue apply` MUST fail with `STALE_CHANGE` and name it. A note doesn't block it. Neither does a producer's `choose` on that change, or a producer's `revise` that gives the choice it needs.

### CUE-518
Under the delegated and autonomous policies, approvals by the agent MUST count for voices, scripts, takes and scenes. Under the consultative policy only the producer's count, and the agent can record just `note` and `revise`. A decision about a delivery is always the producer's.

### CUE-519
`scene.stale` MUST be true exactly when an earlier approval of the scene, its script, its takes or its voices no longer covers the current version.

### CUE-520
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

- Report the effective editorial mode in the top-level `policy` field of the existing `cue next` response, as specified in `changes/0191-next.md` and illustrated in `cue-design.md`. This makes the initial mode and subsequent policy transitions directly observable for CUE-509.

- A reviewed content revision is the beginning of the review window for an explicit `--revision` guard. A decision on the same target recorded against that revision invalidates the guard, including when both reports arrive concurrently.

## Notes

A change lists each decision with its target, its reason, what has been heard of the target and what still blocks it, so that the agent sees that before it applies the change.

- The offline public evals cover CUE-509 through CUE-520 in `packages/cue/evals/policy_decisions_test.go`, `policy_authority_test.go` and `policy_versions_test.go`. The targeted pre-implementation run used `CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_(509|51[0-9]|520)_' -count=1 -json` with both provider keys unset. The tests compiled, and every assigned ID had an active failure against the baseline. The baseline does not expose `attest decision`, `project.decide`, target history or `scene.stale`. Concurrent cases synchronize two independent Cue processes through the existing offline eval harness.
- Existing guards for CUE-393, CUE-427, CUE-466, CUE-467, the CUE-470 decision subcase, CUE-484 and CUE-499 become due with this change. Their coverage and gates remain in place.
- Four new cases use existing help guards for later public routes. `Test_CUE_515_RetakeRemedyGivesNoAuthorityToReplaceTheScriptOrSelectAnUnrelatedTake` and `Test_CUE_517_RealIssueRemedyRecordedAfterRunMakesTheAffectedChangeStale` depend on `issues` for a real remedy. `Test_CUE_518_DeliveryDecisionsAlwaysBelongToTheProducer` depends on `deliver` for a real delivery. `Test_CUE_512_VoiceSampleAndPermissionAreApprovalInputs` depends on `voice-references` for listening samples and generation permission. Each ID also has separate active coverage.
- The command route and script bindings can be added in `internal/command` and `internal/scripthost`. The review ledger, approval calculation, saved changes, run commit and scene choice logic already have implementation-writable files in `internal/project`.
- Fireweed verification reported `LIMIT_EXCEEDED` on `time_ms` in the existing `Test_CUE_395_DefaultScriptTimeAndCatalogWaitAreIndependent` eval. With `CGO_ENABLED=0` and both provider keys unset, `go test ./packages/cue/evals -run '^Test_CUE_395_DefaultScriptTimeAndCatalogWaitAreIndependent$' -count=5 -v` passed all five isolated runs in 0.56–0.79 seconds each. The targeted baseline log accounts for all 27 new cases, with 23 failures across CUE-509 through CUE-520 and the four skips listed above.
- The prior audit in `9402fe5` flagged CUE-509 because delegated and autonomous policy both allowed the recorded-scene edits and agent approvals that the earlier evals used as evidence. CUE-509 now reads `cue next` in an independent process immediately after project initialization and following each producer transition through consultative, autonomous and delegated policy. It also checks the effective policy after rejected requests. The existing checks for preserved work, retained decisions and edit authority continue to run.
- The targeted rerun from the 0176 baseline used `CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_(509|51[0-9]|520)_' -count=1 -json` with both provider keys unset. It compiled and reported 24 failures covering all 12 assigned IDs, with the same four guarded skips. The new fresh-project eval failed because the baseline `cue next` response has no `policy` field.
- The implementation persists decisions separately from content revisions. Saved changes carry each decision's version, reason, heard evidence and blockers. Apply checks authority, intervening editorial decisions, and current approval inputs within the catalog write transaction. Producer revision requests are consumed when a covered edit commits.
- The combined offline run of CUE-393, CUE-427, CUE-466, CUE-467, CUE-470, CUE-484, CUE-499 and CUE-509 through CUE-520 passed with all due decision guards active. The existing skips for later public routes remained in place. No frozen evals or public Go interfaces changed.
## Provenance

- evals 2027-01-01T05:03:55.579355678Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=622 failing=51 passing=554
- audit 2027-01-01T05:04:22.550025347Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T05:19:45.182491439Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=650 failing=0 passing=640

## Audit

No findings; checked CUE-509, CUE-510, CUE-511, CUE-512, CUE-513, CUE-514, CUE-515, CUE-516, CUE-517, CUE-518, CUE-519, CUE-520
