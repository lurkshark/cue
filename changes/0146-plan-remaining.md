---
module: cue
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

### new:remaining-work
`estimate --remaining` MUST list each recording job of the covered scenes once, with the action that `estimate SCENE` gives it: `record`, `reuse`, `duplicate`, `pending`, `blocked` or `unpriced`. The one difference is that an exact request which an earlier scene in the list will record is a `duplicate`. Drafts are covered as `blocked`. Retired scenes are left out.

### new:remaining-cost
`new_estimate_micros` and `new_reserve_micros` MUST count only the jobs whose action is `record`. `unpriced_jobs` counts jobs that would be new work but have no price, so that the totals aren't taken for the full cost. `fits_budget` is true only if there are no unpriced jobs, no unsettled costs without a hold, and `new_reserve_micros` is within the available budget.

### new:remaining-blockers
Jobs stopped for the same reason MUST appear under one entry in `blockers`, in program order. A missing generation reference for one voice is one entry, however many scenes use that voice. Different voices are different reasons.

### new:remaining-reads-only
The command MUST NOT issue a quote, reserve money, contact a provider, or change the project. It needs no credentials. While it checks retained audio, other commands can read and change the project without waiting for it, and its result describes the revision it reports.

### new:remaining-next-step
`next_args` MUST lead to `estimate` for the first scene with a job to record. If there is none, it leads to the first pending job, and otherwise to `next`.

### new:remaining-selection
An unknown scene MUST fail with the same error as in `estimate SCENE`, and so must a retired one. A scene given twice is covered once. No failure returns a partial plan.

## Modified

## Removed

## Decisions

- plan-remaining: The plan issues no quotes. A quote lasts an hour, and a long production takes longer than that to authorize and record.
- plan-remaining: Ordering several scenes with one command is a separate change. It would spend money, and a plan used on a real production will show what it has to handle.

## Notes

From issue #28. This is its preflight report. Bounded concurrency, dispatch, resume and pausing after a shared failure are left out.

`EstimateRecordings` in `project/recording_quotes.go` gives each job its action for one scene and freezes the quotes in the same pass. Its `seen` map finds duplicates within a scene. `inspectRequestReuse` in `project/request_reuse.go` already matches a retained take from any scene by request digest, so a duplicate can be reused once the first one is recorded. It decodes every matching take, which is the slow part. Change 0140 deals with the same kind of wait for program checks.

A blocker's reason is text today. Group by the error and its subject, not by the scene's wording.

For the evals, use the fixture from the issue, spread over several scenes: a reusable take, a duplicate request, a blocked scene, an outstanding job and a new request. Add a second scene blocked by the same voice.
