---
audit_rounds: 2
module: cue
phase: applied
run: 20261222T102510-c98f008734558086a1ae0686
---

## Motivation

A complete pass through a long recording should survive restarts, overlaps and interrupted retrieval.

## Interface

cue review REF [--page N]; cue review REF --heard START_MS END_MS --sha HASH --note TEXT; cue history REF. Begin with raw takes.

Start review with no logged issues. Compare the first page under delegated, consultative and autonomous policies. Keep the instructions compact and usable before later issue commands exist.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-034
Review MUST offer overlapping ordered pages covering every frame including the last, with label, stage, source hash, coordinates, scene cue context and a continuation through the listening bridge. Reopening with identical audio and settings reuses verified preparation. Detect a corrupt cached page and recover from the original.

### CUE-035
Only an explicit valid heard report MUST add an observation with exact audio identity, interval, actor and note. Reject stale identity, blank evidence and invalid spans. history MUST recover reports separately from content edits. Fetching a page or recording a note cannot approve a take.

### CUE-036
status MUST show union coverage, never double-count overlaps and distinguish unknown, partial and complete. next MUST target the earliest uncovered interval when review is next. Coverage cannot transfer between different recordings or raw and edited stages.

### CUE-037
Before a defect is filed, the first review page MUST identify who may act under the current policy. Ask for scene, time, evidence, expectation and observation. Prompt the agent to compare editing, regeneration with revised direction and appropriate acceptance, weigh quality, cost, continuity and performance risk, then record a choice before acting. Playback alone grants no approval.

## Modified

## Removed

## Decisions

- Raw review accepts a `take:ID`. Page numbers start at 1 and default to 1. Pages use the listening bridge's `digest`, `source_sample_rate`, `start_frame`, `end_frame`, and `duration_ms` fields, with `ref`, `stage: "raw"`, `scene`, `page`, a distinct `label`, and relevant `cue_ids`.

- A page receipt provides `listen_args` to export compact mono via an `audio:` handle and a fresh `<path>`. It provides `next_args` while another page exists.

- Take history exposes a chronological `observations` array. Each observation gives the take `ref`, `digest`, `stage`, `start_ms`, `end_ms`, `actor`, and verbatim `note`. Recording observations leaves the content revision intact.

- Scene status exposes a `review` array for selected recordings. Each entry identifies `ref`, `digest`, and `stage`, with a coverage `status` of `unknown`, `partial`, or `complete`, plus `covered_frames` and `total_frames` in the source clock.

- When directing the listener to unfinished review, `next` gives the first gap in `uncovered.start_frame` and `uncovered.end_frame`. Its `next_args` opens a review page containing the first uncovered frame, which may include preceding context.

- The first page uses the existing `policy` and `authority` fields to describe current discretion. It provides the review instructions in `guidance`.

- Pages cover up to 20 seconds with a 2-second overlap. Resume uses the first page containing the gap's opening frame.

- Before the selected recordings have heard evidence, `next` leads to the recording check. A successful check hands off to review for that scene, and once evidence exists `next` resumes the first unfinished selection in scene and job order.

- The CLI records the actor as `agent` for an explicit heard report. Timed cue IDs follow the page's source interval, untimed cues provide context for the performance, and an isolated recording identifies its own cue.

## Notes

- The focused CGO-disabled eval run compiled and failed all six new tests across CUE-034 through CUE-037. The current dispatcher returns `USAGE` for review and its help, history rejects take references with `INVALID_DOCUMENT_REF`, and scene status has no coverage summary.
- `fireweed verify review-pages`, the CGO-disabled Go suite with CUE-034 through CUE-037 skipped, and the boundary hook passed with `GOPROXY=off`. Fireweed reported existing case-count warnings for CUE-005, CUE-013, and CUE-018.
- Implementation-writable entry points are `packages/cue/internal/entry/run.go` and `help.go`, with playback support in `listen.go` and `playback_handles.go`. Preparation, observations and coverage can live in disposable files under `packages/cue/internal/project/` alongside `media_store.go`, `catalog.go`, `scene_status.go` and `scene_store.go`. First-page authority can reuse the policy exposed by `interview.go`. No public API stubs are needed.
- The scope is raw takes. The coverage eval checks isolation between recording identities and requires the raw stage on receipts and status. A cross-stage transfer test needs the later edited-recording interface.
- After audit, added a CUE-036 eval that reports a byte-identical alternate take and confirms the selected take's coverage stays unknown. It also checks that an unregistered `edit:` reference with the raw take's ID and digest cannot read the take or add evidence to it. The `repair-coverage` change (0040) explicitly requires the positive case with both raw and edited audio present.
- The CGO-disabled focused rerun compiled and failed all seven review tests across CUE-034 through CUE-037. The new eval reached the public API and failed on the missing `review --heard` and take `history` behavior. With `GOPROXY=off`, `fireweed verify review-pages` and the Go suite excluding those IDs passed.
- After the second audit, added a conditional CUE-036 eval that commits a trim through `cue run --apply` and reopens the project through the public interface. It checks that existing raw evidence gives the registered edit no coverage and that completing the edit's review preserves the partial raw coverage and raw history.
- The CGO-disabled focused run compiled and reproduced fail-first failures for all four assigned IDs. The new eval skipped because `cue help review` does not yet advertise `edit:` references. With `GOPROXY=off`, `fireweed verify review-pages`, the Go suite excluding CUE-034 through CUE-037, and the boundary hook passed.
- Implementation passed the focused CUE-034 through CUE-037 evals, the full Go suite, `fireweed verify review-pages`, and the boundary hook with CGO disabled and `GOPROXY=off`. The registered-edit eval skipped as expected in this phase. Fireweed reported the existing case-count warnings for CUE-005, CUE-013, and CUE-018.
- An offline CLI smoke test passed the initial check-to-review handoff, fractional EOF and compact subrange playback at a 44.1 kHz source rate, cache recovery through an existing handle, and concurrent heard reports with unchanged content revision and exact union coverage.
## Provenance

- evals 2026-12-22T10:32:31.764683Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=208 failing=9 passing=198
- audit 2026-12-22T10:33:43.970606Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T10:35:51.161688Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=209 failing=10 passing=198
- audit 2026-12-22T10:36:55.551459Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T10:40:11.699219Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=210 failing=10 passing=198
- audit 2026-12-22T10:40:57.591928Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T10:49:23.156186Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=216 failing=0 passing=214

## Audit

No findings; checked CUE-034, CUE-035, CUE-036, CUE-037
