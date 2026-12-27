---
already_satisfied:
    - CUE-194
    - CUE-195
bases:
    CUE-194: "83016983"
    CUE-195: 86cce02e
module: cue
phase: applied
run: 20261227T005715-83e12d28a98bd69ade002eb2
---

## Motivation

A director must be able to order a line again after a failed attempt. Today an expired key, a rate limit or a dropped connection blocks that exact request permanently. After the attempt is settled at zero, `cue estimate` still offers a new recording and accepts a new grant, but submit returns the old job, reports success and orders nothing. The only escape is to change the script.

An attempt that has a generation ID can be stuck one step earlier. If the provider has no cost for that ID, `cue sync-cost` cannot settle it and `cue charge` refuses to.

## Interface

`cue submit QUOTE --grant ID`, `cue charge JOB MICROS --reason TEXT` and `cue estimate SCENE` keep their arguments. Estimate rows gain the action `pending`, with the blocking job in `attempt`.

## Added

### CUE-216
Once a failed or uncertain attempt is settled and has no recoverable delivery, submitting its request with a new quote and an unused grant MUST place exactly one new order, subject to every usual pre-submission check. The settled attempt keeps its status and charge. Replaying its original quote or grant MUST return that attempt without a request.

### CUE-217
When an unsettled attempt without a delivery already covers a job's exact request, estimate MUST report action `pending`, name that attempt and exclude the job from new quotes and totals. The attempt's own next action leads to polling, recovery or settlement.

### CUE-218
When a completed `sync-cost` lookup finds no usable cost for a retained generation ID, `charge` MUST accept an explicitly verified amount for that job. Before such a lookup, or after an authentication or connection failure, `charge` MUST still refuse and point to `sync-cost`.

## Modified

### CUE-194
Identical concurrent submissions and repeated commands after restart MUST reuse an existing receipt or return the pending attempt, never another POST or hold. An attempt without a delivery stays pending until its charge is settled. Check cache before requiring new spending. A known damaged delivery requires recovery. Repeated intent cannot silently regenerate it.

### CUE-195
On ambiguous timeout, transport error or invalid delivery, Cue MUST retain the attempt and hold as uncertain, expose recovery instructions and block duplicate submissions until the charge is settled. Distinguish provider HTTP rejection evidence from connection failure. Do not assume a zero charge or automatically retry an ambiguous POST.

## Removed

## Removed decisions

- settle-charges: An OpenRouter job with a retained generation ID uses `sync-cost` for initial settlement. An uncertain attempt also accepts a verified manual charge.

## Decisions

- billing-lookup: A fully read HTTP 404, a valid response with no billing record, or a matching billing record with an unusable cost enables manual settlement. An intervening failed lookup clears that eligibility while the job remains unsettled.
- recording-quotes: Exact duplicates of a pending request each identify the same attempt. A queued job or a job with retained delivery evidence can still block a new quote after its charge is settled.

## Notes

CUE-194 and CUE-195 only state when an attempt stops blocking. Their evals can already pass.

A queued fal job is neither failed nor uncertain, so settling its charge early does not allow a second order. CUE-198 requires a failed lookup to leave the job's ledger row unchanged, so record the lookup outcome separately.

The CGO-disabled fail-first evals use `cue.RunWith` with intercepted transports, fake credentials, and synthetic audio. CUE-194 and CUE-195 pass on the current implementation.

- CUE-216 submits a fresh quote and grant after a confirmed zero charge on an HTTP 429 or a nonzero charge on a timed-out order. The current implementation returns the original job and sends zero POSTs. The queued fal and recoverable delivery controls pass.
- CUE-217 gets `record` and a new quote for reserved, uncertain, rejected, and queued attempts. Priced pending rows also inflate the new estimate and reserve totals. The layered fixture checks both the original scene and another scene with the same sound request.
- CUE-218 still returns `BILLING_LOOKUP_REQUIRED` for ready jobs after completed lookups with a null or malformed cost. For an uncertain job with a retained generation ID, it accepts a manual charge before lookup and after authentication or connection failure.

The full Fireweed module eval hook passed 506 top-level tests and reproduced six expected top-level failures across CUE-216 through CUE-218. The Fireweed boundary check passed.

Implementation can extend `packages/cue/internal/project/provider_submission.go` and `kept_delivery.go` for replay and recovery, `packages/cue/internal/project/recording_quotes.go` for pending estimates, and `packages/cue/internal/project/spend_settlement.go` with `packages/cue/internal/entry/spend_settlement.go` and `pending_billing.go` for durable lookup evidence. The public `api.go` already supports the command arguments and injected transport.

Implementation verification passed with `CGO_ENABLED=0 fireweed verify changes/0088-reorder-failed-request.md`, including the module evals and boundary check. Go needed a writable build cache in `/tmp` because the default cache was inaccessible in the sandbox.

## Provenance

- evals 2026-12-27T01:07:14.791164Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1411 failing=13 passing=1398
- audit 2026-12-27T01:08:00.677139Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T01:14:44.682984Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1411 failing=0 passing=1411

## Audit

No findings; checked CUE-194, CUE-195, CUE-216, CUE-217, CUE-218
