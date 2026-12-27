---
already_satisfied:
    - CUE-194
    - CUE-195
bases:
    CUE-194: "83016983"
    CUE-195: 86cce02e
module: cue
---

## Motivation

A director must be able to order a line again after a failed attempt. Today an expired key, a rate limit or a dropped connection blocks that exact request permanently. After the attempt is settled at zero, `cue estimate` still offers a new recording and accepts a new grant, but submit returns the old job, reports success and orders nothing. The only escape is to change the script.

An attempt that has a generation ID can be stuck one step earlier. If the provider has no cost for that ID, `cue sync-cost` cannot settle it and `cue charge` refuses to.

## Interface

`cue submit QUOTE --grant ID`, `cue charge JOB MICROS --reason TEXT` and `cue estimate SCENE` keep their arguments. Estimate rows gain the action `pending`, with the blocking job in `attempt`.

## Added

### new:reorder-settled-attempt
Once a failed or uncertain attempt is settled and has no recoverable delivery, submitting its request with a new quote and an unused grant MUST place exactly one new order, subject to every usual pre-submission check. The settled attempt keeps its status and charge. Replaying its original quote or grant MUST return that attempt without a request.

### new:estimate-pending-attempt
When an unsettled attempt without a delivery already covers a job's exact request, estimate MUST report action `pending`, name that attempt and exclude the job from new quotes and totals. The attempt's own next action leads to polling, recovery or settlement.

### new:charge-after-lookup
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

## Notes

CUE-194 and CUE-195 only state when an attempt stops blocking. Their evals can already pass.

A queued fal job is neither failed nor uncertain, so settling its charge early does not allow a second order. CUE-198 requires a failed lookup to leave the job's ledger row unchanged, so record the lookup outcome separately.
