---
module: cue
phase: applied
run: 20261230T224703-48dde28bd6dc0433fc962e49
---

## Motivation

In a 27-scene production, a helper script reported every take as heard from start to end, although only parts of them had been played. Cue then showed all the raw takes as fully reviewed. There was no way to take the reports back, so `next` never returned to the parts that nobody had heard. A director who finds such a mistake must be able to correct it and keep a record of what happened.

## Interface

- `review REF --withdraw OBSERVATION --reason TEXT` withdraws one heard report.
- Each heard report has an `id`, in the result of `review REF --heard` and under `observations` in `history REF`.
- A withdrawn report has `withdrawn_reason` in `history REF`.

## Added

### CUE-315
`review REF --withdraw OBSERVATION --reason TEXT` MUST stop that report from counting as listening. Coverage in `status`, `next`, `check`, the delivery audit and scripts is then what the remaining reports for the same audio give. If two reports overlap, the part covered by the other one still counts. `next` can lead to the interval again.

### CUE-316
`history REF` MUST keep a withdrawn report in its place with its original interval, actor and note, and add `withdrawn_reason`. Reports that count have no such field. This holds across restarts and in saved copies.

### CUE-317
Every heard report MUST have an `id` that is unique in the project and doesn't change, including reports made before this change.

### CUE-318
An unknown report, or one that belongs to another `REF`, MUST fail with `OBSERVATION_NOT_FOUND`. A blank reason fails with `WITHDRAWAL_REASON_REQUIRED`. Withdrawing a report again succeeds, changes nothing and returns the first reason. No failure changes coverage or history.

### CUE-319
Withdrawing a report MUST NOT change the content revision, a decision, an approval, an issue or any other report. The same interval can be reported again after it is heard.

### CUE-320
Help for `review` and the guidance on review pages MUST say to report only the intervals that were played and heard, that a passed check or an exported file is not evidence of listening, and how to withdraw a wrong report.

## Modified

## Removed

## Decisions

- withdraw-heard: Withdrawing works even if the audio is missing or altered, because it removes a claim and doesn't make one.
- withdraw-heard: Cue still accepts a report for a whole take. It can't tell what the caller heard, and a short take is often heard in one go.

## Notes

From the comment on issue #53. The review session, batch reports and playback evidence that #53 and #37 ask for are left out.

`ReportHeard`, `reviewHistory` and the coverage query are in `project/review.go`. The `position` of each row in `review_observations` is already unique and fixed, so it can supply the ID for existing reports. Recording a withdrawal needs a catalog version increase. `save_catalog.go` lists the tables that a saved copy keeps, and `save_evidence.go` changes delivery references in the copy.

For the evals, use the case from the issue. Report a 60-second take as heard from start to end, withdraw that report, then report the first and last 10 seconds. Coverage is 20 seconds, and `next` starts at 10 seconds.

The evals in `packages/cue/evals/withdraw_heard_test.go` exercise the public command boundary in fresh processes. They check the 60-second case through scene and project status, next, check and Starlark status. The delivery audit covers the exact remaining intervals after an overlapping report is withdrawn. The persistence cases reopen a saved delivery under its local reference and open a catalog with the version-4 review table and pre-ID reports. Other cases cover nonmutating refusals, repeated withdrawal, editorial state, reporting an interval again, unavailable media and guidance on later review pages.

Fail-first command

```sh
env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off GOSUMDB=off \
  go test ./packages/cue/evals -run '^Test_CUE_(315|316|317|318|319|320)_' -count=1
```

The tests compiled and all nine focused evals failed on the pre-change implementation. The successful-withdrawal cases reached heard responses without an ID (CUE-315, CUE-316, CUE-318 and CUE-319). The migration case reached a version-4 report in history without an ID (CUE-317). An unknown observation returned `USAGE` instead of `OBSERVATION_NOT_FOUND` (CUE-318). Review help and both review pages lacked the required guidance (CUE-320).

Implementation-writable paths include `packages/cue/internal/entry/review.go` and `help.go` for dispatch, diagnostics and guidance, and `packages/cue/internal/project/review.go`, `review_ledger.go` and `catalog_version.go` for the ledger, shared coverage, history and upgrade. The copy and delivery reference handling in `packages/cue/internal/project/save_catalog.go` and `save_evidence.go` is also writable. The existing command facade covers every eval.
## Audit

No findings; checked CUE-315, CUE-316, CUE-317, CUE-318, CUE-319, CUE-320
## Provenance

- evals 2026-12-30T22:57:00.353407849Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1711 failing=15 passing=1696
- audit 2026-12-30T22:57:23.474198667Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-30T23:02:42.104544176Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1714 failing=0 passing=1714

