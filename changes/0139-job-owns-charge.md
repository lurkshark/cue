---
module: cue
---

## Motivation

A producer can report the cost of an order with `charge --external` before Cue knows that the order was its own. For example, Cue is stopped after OpenRouter answers, the producer finds the order on the OpenRouter dashboard and reports it, and `recover` then restores the job. Settling that job adds the same cost again. The budget shows more spent than was paid and can refuse an order that the producer can afford.

## Interface

- `external_micros` and `external_charges` leave out an order that Cue has since matched to one of its own jobs.

## Added

### new:job-owns-charge
When a job gets a generation ID or fal request ID that was already reported as an outside charge from the same provider, that order MUST count only as the job. The outside charge leaves `confirmed_micros`, `external_micros` and `external_charges`. This applies however the job got the ID, including from the provider's response or `recover`, and in every place that shows the budget or the list. Other outside charges stay as they are.

### new:owned-charge-settles
A reported outside amount MUST NOT settle the job or change its hold. The job is settled in the usual way, through `sync-cost` or `charge JOB`. Its own charge is then the only one counted, even if the amount differs from the one reported.

## Modified

## Removed

## Decisions

- The job's own record wins because it has the hold, the request and a cost that Cue can look up. The outside amount is only what the caller reported.

## Notes

Found in the review of pull request #46, which implements the changes up to 0137. This change needs `outside-charges` from that queue. That change already refuses an outside charge when a job has the ID. This one covers the other order of events.

If a job never gets an ID, Cue cannot match it to an outside charge. Help for `charge` already says to settle such a job with `charge JOB`.

A prototype left the stored rows alone and excluded matched ones from the two queries that read `spend_external_charges`, in `project/spend_budget.go` and `project/external_charges.go`. That covers every way a job can get its ID and needs no catalog version increase. For the recovery case, take the kept delivery fixture in `evals/keep_paid_bytes_test.go` and remove the ID from the catalog, as if the catalog was locked when the response arrived.

Before the fix, one order of 500 micros counted as 1,000 after settlement. With the prototype it counted as 500.
