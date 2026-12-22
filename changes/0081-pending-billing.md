---
module: cue
---

## Motivation

Fresh agents must settle several delayed costs without waiting indefinitely or replaying purchases.

## Interface

cue sync-cost --pending [--wait SECONDS], cue next, project.budget(), project.jobs().

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### new:pending-billing-batch
Cue MUST attempt each unsettled OpenRouter remote ID, persist successes immediately and report skipped and outstanding jobs. Zero wait means one pass. Retry only billing GETs for delayed metadata, 404, 429 and transient server errors within one shared bounded deadline. A settled retry performs no request.

### new:pending-billing-visibility
Report holds, charges, overruns and actionable recovery from the same ledger in hosted summaries and resume guidance. A zeroed project MUST still permit reconciliation. Neither remote lookup errors nor an interrupted batch release unresolved funds.

## Modified

## Removed

## Decisions
