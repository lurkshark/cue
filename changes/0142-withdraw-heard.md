---
module: cue
---

## Motivation

In a 27-scene production, a helper script reported every take as heard from start to end, although only parts of them had been played. Cue then showed all the raw takes as fully reviewed. There was no way to take the reports back, so `next` never returned to the parts that nobody had heard. A director who finds such a mistake must be able to correct it and keep a record of what happened.

## Interface

- `review REF --withdraw OBSERVATION --reason TEXT` withdraws one heard report.
- Each heard report has an `id`, in the result of `review REF --heard` and under `observations` in `history REF`.
- A withdrawn report has `withdrawn_reason` in `history REF`.

## Added

### new:withdraw-heard-report
`review REF --withdraw OBSERVATION --reason TEXT` MUST stop that report from counting as listening. Coverage in `status`, `next`, `check`, the delivery audit and scripts is then what the remaining reports for the same audio give. If two reports overlap, the part covered by the other one still counts. `next` can lead to the interval again.

### new:withdrawn-report-history
`history REF` MUST keep a withdrawn report in its place with its original interval, actor and note, and add `withdrawn_reason`. Reports that count have no such field. This holds across restarts and in saved copies.

### new:heard-report-id
Every heard report MUST have an `id` that is unique in the project and doesn't change, including reports made before this change.

### new:withdraw-refusals
An unknown report, or one that belongs to another `REF`, MUST fail with `OBSERVATION_NOT_FOUND`. A blank reason fails with `WITHDRAWAL_REASON_REQUIRED`. Withdrawing a report again succeeds, changes nothing and returns the first reason. No failure changes coverage or history.

### new:withdraw-changes-only-coverage
Withdrawing a report MUST NOT change the content revision, a decision, an approval, an issue or any other report. The same interval can be reported again after it is heard.

### new:heard-only-what-played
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
