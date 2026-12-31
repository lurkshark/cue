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
A part MUST become `recorded` only when its complete audio is stored, decodes and isn't silent. It is judged by its bytes, whatever its content type says. The first recording of a scene's job is selected only if its request still matches the project. Otherwise it is kept as a take. An existing selection stays.

### new:was-cue-193
Holds MUST be taken one at a time. If only one of two competing parts fits the budget, one is sent and the other is refused, also across processes.

### new:was-cue-194
Running `cue submit` again MUST continue the order. It skips recorded parts and sends those for which no hold was ever stored. Storing the hold counts as sending. A part whose process stopped before an answer was stored becomes `uncertain` when the provider's time limit has passed, and MUST NOT be sent again. Until then it is `pending`. Two processes submitting one order send each part once.

### new:was-cue-195
After a timeout, a lost connection or an unusable response, the part MUST be `uncertain`, keep its hold and never be sent again by this order. A charge of zero is never assumed.

### new:was-cue-274
When a provider rejects a part, its state MUST be `failed` with the HTTP status and the provider's reason if it gave one, kept across restarts. The hold stays until the charge is settled. The other parts continue.

### new:partial-order
An order with parts that failed or are still missing MUST make `cue submit` exit nonzero and list them, with every recording that arrived kept and usable.

### new:checked-before-sending
Before sending each part, `cue submit` MUST check the grant, the expiry of the grant and the order, the budget, the permission for each reference, the provider's key, and that the part still matches the project. If a check fails, the part isn't sent and takes no hold, and the result names it and the reason. Parts already sent are still collected.

### new:one-purchase
Just before sending a part, `cue submit` MUST look for the same request in every order of the project. If a verified recording exists, the part is `reused`. If another part with that request is pending, has an unsettled charge or waits for recovery, or its paid recording is damaged, the part isn't sent, takes no hold and names the other one. This check and storing the hold MUST be one transaction.

## Modified

## Removed

## Decisions

- A grant pays for each request once. A failed or uncertain part keeps its hold until it is settled and is never sent again under the same order.

- Repeating a submission after its deadline can return the retained jobs, including failed ones, but never starts a new purchase.

- An HTTP 4xx or 5xx response records a failed attempt and leaves its hold in place until the charge is reconciled.

- A queued part, or one with evidence of a delivered recording, still blocks buying the same request again after its charge is settled. The exception is a fal part that was reported complete without a usable result.

- Report a provider's failure reason as the provider's own text and never as advice from Cue.

## Notes

Requests go through the `providers` module. Evals use the injected transport and synthetic audio only.
