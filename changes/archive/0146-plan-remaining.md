---
module: cue
phase: applied
run: 20261230T235641-1a176f99af0064e7414402ea
---

## Motivation

Recording 23 scenes took shell loops, individual job logs and a separate ledger. `estimate SCENE` covers one scene at a time, and `estimate --script` prices every active scene as if nothing had been recorded. Several four-speaker orders failed before their common cause was noticed. Before spending more, a producer needs one view of what is left to record, what stands in the way and what the rest will cost.

## Interface

`estimate --remaining [SCENE ...]` covers the given scenes, or every active scene. It returns:

- `scenes`, in program order, each with `scene` and its `jobs` as in `estimate SCENE`, but without quotes.
- `counts`, the number of jobs for each `action`.
- `new_estimate_micros` and `new_reserve_micros` for the jobs to record, and `unpriced_jobs`.
- `blockers`, each with a `reason` and the `jobs` it stops, given as `scene` and `job`.
- `budget`, as in `cue budget`, and `fits_budget`.

`estimate SCENE` and `estimate --script` stay as they are.

## Added

### CUE-336
`estimate --remaining` MUST list each recording job of the covered scenes once, with the action that `estimate SCENE` gives it: `record`, `reuse`, `duplicate`, `pending`, `blocked` or `unpriced`. The one difference is that an exact request which an earlier scene in the list will record is a `duplicate`. Drafts are covered as `blocked`. Retired scenes are left out.

### CUE-337
`new_estimate_micros` and `new_reserve_micros` MUST count only the jobs whose action is `record`. `unpriced_jobs` counts jobs that would be new work but have no price, so that the totals aren't taken for the full cost. `fits_budget` is true only if there are no unpriced jobs, no unsettled costs without a hold, and `new_reserve_micros` is within the available budget.

### CUE-338
Jobs stopped for the same reason MUST appear under one entry in `blockers`, in program order. A missing generation reference for one voice is one entry, however many scenes use that voice. Different voices are different reasons.

### CUE-339
The command MUST NOT issue a quote, reserve money, contact a provider, or change the project. It needs no credentials. While it checks retained audio, other commands can read and change the project without waiting for it, and its result describes the revision it reports.

### CUE-340
`next_args` MUST lead to `estimate` for the first scene with a job to record. If there is none, it leads to the first pending job, and otherwise to `next`.

### CUE-341
An unknown scene MUST fail with the same error as in `estimate SCENE`, and so must a retired one. A scene given twice is covered once. No failure returns a partial plan.

## Modified

## Removed

## Decisions

- plan-remaining: The plan issues no quotes. A quote lasts an hour, and a long production takes longer than that to authorize and record.
- plan-remaining: Ordering several scenes with one command is a separate change. It would spend money, and a plan used on a real production will show what it has to handle.
- Before setup, a covered draft has a blocked performance job. Sound jobs enter the plan once setup freezes the strategy that defines their routes.

## Notes

From issue #28. This is its preflight report. Bounded concurrency, dispatch, resume and pausing after a shared failure are left out.

`EstimateRecordings` in `project/recording_quotes.go` gives each job its action for one scene and freezes the quotes in the same pass. Its `seen` map finds duplicates within a scene. `inspectRequestReuse` in `project/request_reuse.go` already matches a retained take from any scene by request digest, so a duplicate can be reused once the first one is recorded. It decodes every matching take, which is the slow part. Change 0140 deals with the same kind of wait for program checks.

A blocker's reason is text today. Group by the error and its subject, not by the scene's wording.

For the evals, use the fixture from the issue, spread over several scenes: a reusable take, a duplicate request, a blocked scene, an outstanding job and a new request. Add a second scene blocked by the same voice.

The public CLI evals in `packages/cue/evals/plan_remaining_test.go` cover all six actions, layered job order, budget thresholds, grouped blockers, project immutability, follow-up commands and selector diagnostics. Outstanding attempts use simulated lost responses. The legacy unsettled-cost case clears the hold on a real attempt because the public submission flow requires a hold. The Linux eval reuses the retained-audio pause fixture to test a status read and a scene commit during planning, then checks the old and fresh results separately.

Fail-first command: `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off GOSUMDB=off go test -mod=readonly ./packages/cue/evals -run '^Test_CUE_(336|337|338|339|340|341)_' -count=1 -v`. The tests compiled and reached the public CLI. Each ID failed because `estimate --remaining` returned `USAGE`. The corresponding single-scene calls returned `SCENE_NOT_FOUND` and `SCENE_RETIRED` for the bad selectors.

Implementation-writable paths are under `packages/cue/internal/entry` and `packages/cue/internal/project`. CLI dispatch, help and result shaping can use `entry/run.go`, `entry/help.go` and `entry/recording_quotes.go`. Shared job evaluation can use `project/recording_quotes.go`, `project/request_reuse.go` and `project/provider_submission.go`. The catalog snapshot and budget paths are in `project/program_inspection.go`, `project/inspection.go` and `project/spend_budget.go`.
## Audit

No findings; checked CUE-336, CUE-337, CUE-338, CUE-339, CUE-340, CUE-341
## Provenance

- evals 2026-12-31T00:04:32.411657185Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1758 failing=16 passing=1742
- audit 2026-12-31T00:04:58.028326149Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T00:13:41.966421472Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1758 failing=0 passing=1758

