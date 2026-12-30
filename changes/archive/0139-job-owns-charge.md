---
module: cue
phase: applied
run: 20261230T040523-87a52256247e393ab05245aa
---

## Motivation

A producer can report the cost of an order with `charge --external` before Cue knows that the order was its own. For example, Cue is stopped after OpenRouter answers, the producer finds the order on the OpenRouter dashboard and reports it, and `recover` then restores the job. Settling that job adds the same cost again. The budget shows more spent than was paid and can refuse an order that the producer can afford.

## Interface

- `external_micros` and `external_charges` leave out an order that Cue has since matched to one of its own jobs.

## Added

### CUE-309
When a job gets a generation ID or fal request ID that was already reported as an outside charge from the same provider, that order MUST count only as the job. The outside charge leaves `confirmed_micros`, `external_micros` and `external_charges`. This applies however the job got the ID, including from the provider's response or `recover`, and in every place that shows the budget or the list. Other outside charges stay as they are.

### CUE-310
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

- CUE-309 retained 543 micros instead of 43 in the budget, billing views, script and audit after an OpenRouter response matched a 500-micro report. CUE-310 counted 925 instead of 425 after recovery and lookup, and 1,000 instead of 500 after manual fal settlement. The budget and outside-order queries are in the implementation-writable project package.
- A real catalog lock reproduced the recovery case. Clearing only the ID after refusing a receipt did not reproduce the same state, so the permanent eval uses a temporary trigger to refuse the response update. It exercises the same recovery without the lock timeout.
- Restarted the eval phase to correct a fixture assumption. The fal test now records the report during the simulated POST, checks the confirmed amount and hold before the request ID arrives, then checks that only the hold remains after acknowledgment. All three cases failed on the original implementation after the match.
- The focused outside-charge and settlement tests passed with the shared query filter. Recovery kept the hold until lookup and counted 425 micros at settlement. The queued fal job counted 500 after manual settlement. No stored report or schema changed.

## Provenance

- evals 2026-12-30T04:12:29.502365459Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1678 failing=3 passing=1675
- audit 2026-12-30T04:12:37.295788849Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-30T04:21:25.761251268Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1678 failing=0 passing=1678

## Audit

No findings; checked CUE-309, CUE-310
