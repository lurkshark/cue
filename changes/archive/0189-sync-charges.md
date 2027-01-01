---
module: cue
phase: applied
run: 20270101T120920-615b5903e025f47b1b916541
---

## Motivation

The estimate is a guess, and the hold stands until the real charge is known. `cue sync` asks for every outstanding charge, and an agent can report one that no provider will confirm. Spending outside Cue, such as in a provider's playground, uses up the same money, so the budget should know about it too.

## Interface

- `cue sync [--wait SECONDS]` settles charges and reads prices. It returns what was settled, what is still open and the budget.
- `cue attest charge part:ID MICROS --reason TEXT` settles one part by hand.

`cue attest charge PROVIDER:GENERATION_ID MICROS --reason TEXT` records a charge that belongs to no order. `project.budget()` lists these in `external_charges`.

## Added

### CUE-615
`cue sync` MUST look up the charge of every unsettled OpenRouter part by its generation ID, and accept it only if the ID matches. The amount is rounded up to a whole micro. A wrong ID, a malformed amount or no answer leaves the hold.

### CUE-616
One failed lookup MUST NOT stop the others. A settled charge is never looked up again. With `--wait`, only lookups that may still succeed are repeated until the time is over. `cue sync` never sends an order.

### CUE-617
`cue attest charge` MUST settle a part once with the given amount, including zero, and replace its hold. The same amount again changes nothing, and another amount fails. A settled part without a recording stays failed or uncertain.

### CUE-618
For a part whose charge can still be looked up, `cue attest charge` MUST be refused and point to `cue sync`, unless a completed lookup found no cost. A failed login or connection doesn't count as a lookup.

### CUE-619
The budget MUST show the same holds, charges and overrun in every command and in scripts. No error or interruption releases a hold.

### CUE-620
`cue sync` MUST read current prices for the project's models and report them next to the estimates that Cue uses, without changing those. It sends no project text or audio.

### CUE-621
A missing key, a rejected login, a redirect or a malformed response MUST give an error for that provider that contains no secret, and the rest of the sync still runs.

### CUE-622
After a failed or uncertain part is settled, a new order with a new grant MUST be able to send its request again, unless a recording was kept for that part. The old order never sends it.

### CUE-623
An outside charge MUST add to the confirmed charges and reduce what is available, without a hold, a grant or a take. Zero is valid.

### CUE-624
Each provider and generation ID MUST count once. The same amount again changes nothing, and another amount fails with `CHARGE_CONFLICT`.

### CUE-625
If the ID belongs to a part of one of the project's orders, the command MUST fail with `CHARGE_BELONGS_TO_PART` and name the part.

### CUE-626
If a part later turns out to have an ID that was reported as an outside charge, the part alone MUST count. The outside charge leaves the totals and the list, and the part is settled in the usual way.

### CUE-627
`project.delivery_report` MUST also list the confirmed charges and open holds of the recordings in the delivery. An open hold never makes intact audio fail.

## Modified

## Removed

## Decisions

- OpenRouter price lookups are anonymous, even when an API key is available.

- A price lookup reads at most 1 MiB of response data and has a five-second deadline that covers reading the body.

- Billing lookups go in ledger order, wait 250 ms between retry rounds and treat HTTP 500, 502, 503 and 504 as temporary.

- If Cue can look up a part's cost, accept a manually reported charge only after a lookup finds no billing record or an unusable cost.

- A charge from outside Cue is the amount the caller reports after checking with the provider. Cue doesn't look it up.

- If a job and an outside charge describe the same provider request, count only the job. It has the hold, the request and a cost that Cue can look up.

## Notes

- The charge evals use public `cue.RunWith` recording transports and synthetic responses for every provider request, including anonymous prices. They verify ledger ordering, retries, settlement and new grants, provider price comparisons, outside charge ownership, and money for the recordings in a published delivery.
- With provider keys unset and CGO disabled, targeted `go test ./packages/cue/evals -run 'Test_CUE_(615|616|617|618|619|620|621|622|623|624|625|626|627)_'` on the recover-recordings baseline failed for all thirteen IDs. Sync did not request charges or prices, `--wait` and charge attestation were unavailable, and a successfully published delivery report omitted its two open holds.
- CUE-018, CUE-383, CUE-401, and CUE-611 through CUE-614 passed on the baseline. A temporary Go overlay bypassed only the availability check to verify earlier gated fixtures. CUE-393 reached the missing `project.budget()` operation, and CUE-584, CUE-589, CUE-596, CUE-599 and CUE-606 reached the missing `cue attest charge` command. Their original guards and assertions remain. The fal queue case still waits for `fal-orders`.
- The recover-recordings process transport now serves valid offline price catalogs and leaves its known billing lookups open so recovery still checks the original hold. The fal queue fixture also serves the offline price routes for the later phase.
- The existing command, project and script host disposable packages can implement the missing behavior through the current public interface.
- Sync recovers local responses before billing. The provider client validates identifiers, amounts and catalog data, and the ledger applies confirmed amounts in write transactions. A completed no-cost lookup remains evidence for the same generation when a later request cannot reach the provider.
- Delivery costs use the render's pinned takes and the selections stored in the published delivery receipt. This covers the selected effect in CUE-627, which was absent from the rendered chapter's take list.
- With CGO disabled and provider keys unset, the final targeted eval run passed 51 tests covering CUE-615 through CUE-627, CUE-611 through CUE-614, the activated earlier spending and apply gates, CUE-018, CUE-383, CUE-401, and CUE-563/564. The fal queue eval retained its `fal-orders` prerequisite. Two temporary offline overlay cases also passed for a pricing body blocked until the five-second deadline and a settled interrupted reservation purchased again with a new grant.
## Provenance

- evals 2027-01-01T12:24:11.212818757Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=990 failing=26 passing=957
- audit 2027-01-01T12:24:43.268556619Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T12:40:46.487471172Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=990 failing=0 passing=989

## Audit

No findings; checked CUE-615, CUE-616, CUE-617, CUE-618, CUE-619, CUE-620, CUE-621, CUE-622, CUE-623, CUE-624, CUE-625, CUE-626, CUE-627
