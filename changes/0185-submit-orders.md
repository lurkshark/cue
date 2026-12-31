---
module: cue
---

## Motivation

This is where money is spent. An order has to survive a lost connection, a closed laptop and a second agent, and never buy the same recording twice.

## Interface

`cue submit ORDER` sends the parts that are still needed, up to four at a time, writes progress to stderr and returns each part with its state, take, charge and next step. States are `recorded`, `pending`, `uncertain`, `failed` and `reused`. OpenRouter needs `OPENROUTER_API_KEY`.

## Added

### new:was-cue-191
Each part MUST be sent at most once, with exactly the frozen model input and only the permitted references. The request and its hold are stored before anything is sent. No key ever appears in output or in the project.

### new:was-cue-192
A part MUST become `recorded` only when its complete audio is stored, decodes and isn't silent. It is judged by its bytes, whatever its content type says. The first recording of a scene's job is selected, and an existing selection stays.

### new:was-cue-193
Holds MUST be taken one at a time. If only one of two competing parts fits the budget or the grant, one is sent and the other is refused, also across processes.

### new:was-cue-194
Running `cue submit` again MUST continue the order. It skips parts that are recorded, never sends a pending or uncertain part again, and sends those that never left. Two processes submitting one order send each part once.

### new:was-cue-195
After a timeout, a lost connection or an unusable response, the part MUST be `uncertain`, keep its hold and not be sent again until its charge is settled. A charge of zero is never assumed.

### new:was-cue-274
When a provider rejects a part, its state MUST be `failed` with the HTTP status and the provider's reason, kept across restarts. The hold stays until the charge is settled. The other parts continue.

### new:partial-order
An order with parts that failed or are still missing MUST make `cue submit` exit nonzero and list them, with every recording that arrived kept and usable.

### new:checked-before-sending
Before sending each part, `cue submit` MUST check the grant and its expiry, the budget, the permission for each reference, the provider's key, and that the part still matches the project. If a check fails, the part isn't sent and takes no hold, and the result names it and the reason. Parts already sent are still collected.

## Modified

## Removed

## Decisions

- A grant pays for each request once. A failed or uncertain attempt keeps its hold until it is reconciled and doesn't permit another attempt under the same grant.

- Repeating a submission after its deadline can return the retained jobs, including failed ones, but never starts a new purchase.

- An HTTP 4xx or 5xx response records a failed attempt and leaves its hold in place until the charge is reconciled.

- A queued job, or one with evidence of a delivered recording, still blocks buying the same request again after its charge is settled.

- Report a provider's failure reason as the provider's own text and never as advice from Cue.

## Notes

Requests go through the `providers` module. Evals use the injected transport and synthetic audio only.
