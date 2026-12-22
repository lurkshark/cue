---
module: cue
phase: applied
run: 20261222T125910-f85fce69510186f56bfdefef
---

## Motivation

When listening reveals a defect, the agent should present real choices before acting.

## Interface

cue issue SCENE FILE, cue issues [ID], cue next. JSON includes id, ref, audio_sha256, stage, start_ms, end_ms, expected, observed, evidence, remedies, recommendation and tradeoffs.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### CUE-060
Cue MUST persist a versioned issue against the exact audio and valid interval with a playable link. Require concrete evidence, expectation and observation, viable choices among edit, regenerate and accept, and a recommendation tied to an offered action. Reject missing rationale, stale audio and invalid times.

### CUE-061
An open issue MUST lead to guidance including the recommended action, comparison of quality, continuity, performance risk and cost, who can decide and which command records it. Preserve separate planned work and open issues. Replaying evidence never selects a remedy. From the first project listening or review response, offer the issue-reporting action with current scene and audio identity when known. Mark missing evidence as input for the listener.

## Modified

## Removed

## Decisions

- The input uses a bare issue `id` and an exact retained audio `ref`. A raw take belonging to the scene can be cited even when another take is selected.

- `remedies` is an array of distinct objects with `action` and nonblank `rationale`. Offer at least two of edit, regenerate, and accept, name one offered action in `recommendation`, and key `tradeoffs` by each offered action with text for `quality`, `continuity`, `performance_risk`, and `cost`.

- Filing and `issues ID` return the issue at the top level with its `scene`, opaque `issue_version`, and runnable compact `listen_args`. The issue version is independent of the project content revision, and `issues` lists records under `issues`.

- Project listening and review expose an `issue_report` with the scene and known audio identity, an `issue_args` command with a file placeholder, and `missing_inputs` named by JSON field. The listener supplies the expectation, observation, and evidence.

- For an open issue, `next` leads to the issue detail through `next_args` and names `cue decide issue:ID` as the remedy-recording command. It exposes the pending choices under `open_issues` and keeps the ordinary production stage and action under `planned_work`.

- A stale digest or damaged original uses the existing `STALE_AUDIO_SOURCE` diagnostic with the cited take as its subject.

- Refiling an identical report for the same scene returns its saved issue version. A different report requires a fresh ID.

- Resume leads with the earliest filed issue in an active scene. Reports for retired scenes remain available through `issues`.

- Batch listening identifies the scene and take when the whole plan points to one retained take. If the plan leaves the scene or take ambiguous, the reporting action asks the listener to supply the missing identity.

## Notes

- The focused fail-first run compiled and failed for CUE-060 with `USAGE` on the issue commands and for CUE-061 because listening and review receipts lack the issue-reporting action. The existing suite passed before the new evals were added and again with CUE-060 and CUE-061 excluded.

- The retained public facade compiled without a stub. Implementation-writable entry points are `packages/cue/internal/entry/run.go`, `help.go`, `listen.go`, `review.go`, and `review_timing.go`. Issue storage can live in `packages/cue/internal/project` beside the catalog and review ledger, with the resume view assembled in `setup.go`.

- `fireweed verify issue-intake` passed the evals phase with CGO disabled, offline Go dependency resolution, and temporary Go and playback caches. Fireweed reported existing case-count warnings for CUE-005, CUE-013, and CUE-018.

- The focused CUE-060 and CUE-061 evals and full `fireweed verify issue-intake` passed in implementation with CGO disabled and offline Go dependency resolution. Fireweed reported case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.

- A CLI smoke run with synthetic PCM verified identical retries, conflicting IDs, duplicate JSON field rejection, the reporting action on batch and review handle playback, and resume behavior across scene retirement and restore.

## Audit

No findings; checked CUE-060, CUE-061
## Provenance

- evals 2026-12-22T13:04:42.993442Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=373 failing=11 passing=358
- audit 2026-12-22T13:05:09.400808Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T13:11:50.393192Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=390 failing=0 passing=386

