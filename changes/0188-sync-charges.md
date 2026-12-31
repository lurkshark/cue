---
module: cue
---

## Motivation

The estimate is a guess, and the hold stands until the real charge is known. `cue sync` asks for every outstanding charge, and an agent can report one that no provider will confirm. Spending outside Cue, such as in a provider's playground, uses up the same money, so the budget should know about it too.

## Interface

- `cue sync [--wait SECONDS]` settles charges and reads prices. It returns what was settled, what is still open and the budget.
- `cue attest charge part:ID MICROS --reason TEXT` settles one part by hand.

`cue attest charge PROVIDER:GENERATION_ID MICROS --reason TEXT` records a charge that belongs to no order. `project.budget()` lists these in `external_charges`.

## Added

### new:was-cue-198
`cue sync` MUST look up the charge of every unsettled OpenRouter part by its generation ID, and accept it only if the ID matches. The amount is rounded up to a whole micro. A wrong ID, a malformed amount or no answer leaves the hold.

### new:was-cue-200
One failed lookup MUST NOT stop the others. Settled parts are never looked up again. With `--wait`, only lookups that may still succeed are repeated until the time is over. `cue sync` never sends an order.

### new:was-cue-199
`cue attest charge` MUST settle a part once with the given amount, including zero, and replace its hold. The same amount again changes nothing, and another amount fails. A settled part without a recording stays failed or uncertain.

### new:was-cue-218
For a part whose charge can still be looked up, `cue attest charge` MUST be refused and point to `cue sync`, unless a completed lookup found no cost. A failed login or connection doesn't count as a lookup.

### new:was-cue-201
The budget MUST show the same holds, charges and overrun in every command and in scripts. No error or interruption releases a hold.

### new:was-cue-186
`cue sync` MUST read current prices for the project's models and report them next to the estimates that Cue uses, without changing those. It sends no project text or audio.

### new:was-cue-187
A missing key, a rejected login, a redirect or a malformed response MUST give an error for that provider that contains no secret, and the rest of the sync still runs.

### new:was-cue-216
After a failed or uncertain part is settled, a new order with a new grant MUST be able to send its request again. The old order never sends it.

### new:was-cue-287
An outside charge MUST add to the confirmed charges and reduce what is available, without a hold, a grant or a take. Zero is valid.

### new:was-cue-288
Each provider and generation ID MUST count once. The same amount again changes nothing, and another amount fails with `CHARGE_CONFLICT`.

### new:was-cue-289
If the ID belongs to a part of one of the project's orders, the command MUST fail with `CHARGE_BELONGS_TO_PART` and name the part.

### new:was-cue-309
If a part later turns out to have an ID that was reported as an outside charge, the part alone MUST count. The outside charge leaves the totals and the list, and the part is settled in the usual way.

### new:money-in-delivery-report
`project.delivery_report` MUST also list the confirmed charges and open holds of the recordings in the delivery. An open hold never makes intact audio fail.

## Modified

## Removed

## Decisions

- OpenRouter price lookups are anonymous, even when an API key is available.

- A price lookup reads at most 1 MiB of response data and has a five-second deadline that covers reading the body.

- Billing lookups go in ledger order, wait 250 ms between retry rounds and treat HTTP 500, 502, 503 and 504 as temporary.

- If Cue can look up a job's cost, accept a manually reported charge only after a lookup finds no billing record or an unusable cost. A later failed lookup removes that eligibility.

- A charge from outside Cue is the amount the caller reports after checking with the provider. Cue doesn't look it up.

- If a job and an outside charge describe the same provider request, count only the job. It has the hold, the request and a cost that Cue can look up.

## Notes
