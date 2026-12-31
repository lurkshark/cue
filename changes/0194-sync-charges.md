---
module: cue
---

## Motivation

The estimate is a guess, and the hold stands until the real charge is known. `cue sync` asks for every outstanding charge, and an agent can report one that no provider will confirm.

## Interface

- `cue sync [--wait SECONDS]` settles charges and reads prices. It returns what was settled, what is still open and the budget.
- `cue attest charge part:ID MICROS --reason TEXT` settles one part by hand.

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

### new:money-in-delivery-report
`project.delivery_report` MUST also list the confirmed charges and open holds of the recordings in the delivery. An open hold never makes intact audio fail.

## Modified

## Removed

## Decisions

- OpenRouter price lookups are anonymous, even when an API key is available.

- A price lookup reads at most 1 MiB of response data and has a five-second deadline that covers reading the body.

- Billing lookups go in ledger order, wait 250 ms between retry rounds and treat HTTP 500, 502, 503 and 504 as temporary.

- If Cue can look up a job's cost, accept a manually reported charge only after a lookup finds no billing record or an unusable cost. A later failed lookup removes that eligibility.

## Notes
