---
module: cue
phase: applied
run: 20261230T000629-414c12ec3cc1bc6d9e590217
---

## Motivation

After OpenRouter rejected an order, `cue next` kept sending the agent to `sync-cost`. OpenRouter had no billing record, so each lookup failed and `next` gave the same advice again. The way out was `charge`, which Cue already allowed but never offered as the next step. The failed order itself pointed to `recover`, which cannot work because no recording arrived.

## Interface

Changes to `next_args` and guidance only. `charge`, `sync-cost`, `recover` and the job fields in `jobs` stay the same.

## Added

### CUE-283
After a completed lookup finds no usable cost, `next_args` for that job MUST lead to `charge JOB <micros> --reason <verification reason>`. This applies to the failed `sync-cost`, `show JOB`, `next`, `status` and hosted billing summaries. The placeholders stay unfilled, and Cue never suggests an amount or treats the missing record as zero.

### CUE-284
The guidance from `next` for such a job MUST also say that `sync-cost JOB` can check again. `sync-cost --pending` still includes the job, and a later lookup that finds the cost settles it. The hold stays until one of the two settles it.

### CUE-285
Before any completed lookup, or when the latest one failed on authentication or connection, `next_args` for a job with a generation ID MUST still lead to `sync-cost JOB`.

### CUE-286
When a provider rejects an order with an HTTP error, `next_args` from `submit` MUST lead to billing for that job, not to `recover`. The hint says that there is no recording to recover and that the hold stays until the charge is settled. An order with an uncertain outcome still leads to `recover`.

## Modified

## Removed

## Decisions

- settle-after-lookup: Billing guidance and `charge` use the same retained lookup result, so Cue offers `charge` exactly when it would accept one.

## Notes

Issue #26. It does not settle a rejected order at zero by itself, because Cue has no proof that a rejected order was free.

`BillingNextArgs` in `internal/cliargs/billing.go` chooses `sync-cost` whenever a generation ID exists. Every billing summary uses it. The lookup result is in `spend_unusable_costs`, and `RecordOpenRouterLookupFailure` already clears it after an authentication or connection failure. Keep the new fact out of the job's JSON, because the CUE-198 and CUE-218 evals expect `jobs` to be the same before and after a failed lookup.

`billingAction` in `entry/resume.go` writes the task text for `next`. `submissionFailure` in `entry/provider_submission.go` always returns `recover`.
## Provenance

- evals 2026-12-30T00:11:16.944527375Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1646 failing=4 passing=1642
- audit 2026-12-30T00:11:37.228053658Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-30T00:16:17.965188755Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1646 failing=0 passing=1646

## Audit

No findings; checked CUE-283, CUE-284, CUE-285, CUE-286
