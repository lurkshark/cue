---
audit_rounds: 1
module: cue
phase: applied
run: 20261222T174317-85db3ef133de6ad8318aca6e
---

## Motivation

The same agent who listens in code needs compact access to decisions and observations.

## Interface

project.status(), project.history(), project.issues(), project.proposals(), project.impact(), project.issue(...), issue.resolve(...), issue.verify(...), review.term_matches(...), review.probe(...), review.windows(...), review.analyze(...).

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-105
Expose the same ordered statuses, coverage, review tokens, impacts, pending approvals, comparison and verification evidence as the commands, filterable by scene and target. Querying MUST never mutate state. Probing, analysis, windows and term matches MUST work on staged media with their actual time coordinates.

### CUE-106
Permit recording an issue, an authorized agent remedy and verification via staged calls with the same validation as commands. No script may impersonate a producer, self-approve, relax policy or authorize a purchase. A failure anywhere in a multi-issue batch MUST leave all issue versions intact. A combined repair MUST validate all affected issues including staged ones, even if a script omits their links. A failed batch cannot commit audio.

## Modified

## Removed

## Decisions

- Hosted status, history and issue queries accept optional `scene=` and `target=` filters and expose the command fields as Starlark dictionaries. A scene status follows `cue status SCENE`, and filtering it by target narrows its approvals. An issue query retains the ordered `issues` list even when it selects one target.
- `project.proposals(scene=...)` returns ordered summaries, and `project.proposals(target=ID)` returns the selected comparison detail. `project.impact().summary()` keeps the existing impact shape.
- Review measurements accept an `Audio` value, and `review.analyze(audio, start_ms, end_ms)` measures a half-open window on that value's clock. `review.term_matches(term, scene=..., audio=...)` uses the selected raw performance when audio is omitted and maps available timing onto the supplied audio when present.
- `project.issue(scene, report)` accepts the command report as a dictionary and returns an issue handle with the current `issue_version`. `issue.resolve(action, version=..., reason=...)` and `issue.verify(outcome, ref, start_ms, end_ms, version=..., evidence=...)` use explicit versions and the caller's agent identity. An identical report reopens the handle at the latest staged or saved version.

- When supplied audio splits, truncates, or repeats a term's source interval, the match retains its canonical occurrence and lists the surviving contributions in `result_windows` on the supplied audio's 48 kHz clock. A single complete contribution also supplies the estimated millisecond bounds.
- A run that stages issue changes cannot save a comparison with `--propose`. Saving a comparison requires committed issue reports and remedy choices.

## Notes

- The focused Go evals built and ran through `cue.RunWith` using synthetic audio and an offline transport. CUE-105 reached the host and failed on missing `project.status`, `project.issues`, `project.proposals`, and the `review` namespace. CUE-106 reached the host and failed on missing `project.issue`. The command-side coverage, proposal and audio measurement fixtures ran successfully.
- The implementation can add hosted adapters in `packages/cue/internal/hosted/` and `packages/cue/internal/entry/hosted.go`, reuse the project and media query operations, and extend `packages/cue/internal/project/working_copy.go`, `issues.go`, `issue_resolution.go`, `issue_verification.go`, `repair.go`, and `run_commit.go` for staged issue validation and persistence. The retained facade produced fail-first evidence without a stub.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify host-editorial` passed the evals phase. The report contains 666 passing cases, 2 skipped cases, and 27 expected failures across the assigned IDs, including parent cases with failing subtests. Existing B02 case-count warnings remain for CUE-005, CUE-013, CUE-018, and CUE-060.
- Corrected the coverage-window reference to append 20,300 ms to the same uncut PCM as the script. Retained the exact digest, plan and fractional EOF checks. The focused fail-first rerun reported undefined review and missing project.issue.

- The first implementation run found the inconsistent reference WAV. Restored the same implementation after an independent re-audit of the corrected eval. The full verification runs against the checkout without overlays.

## Provenance

- evals 2026-12-22T17:52:30.343554Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=695 failing=27 passing=666
- audit 2026-12-22T18:06:10.800124Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T18:07:28.90429Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=695 failing=27 passing=666
- audit 2026-12-22T18:08:20.377076Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T18:09:06.45711Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=695 failing=0 passing=693

## Audit

No findings; checked CUE-105, CUE-106
