---
module: cue
phase: applied
run: 20270101T094938-5a9a666b94603a7ad15071a6
---

## Motivation

A scene took a quote, a grant and a submit for each job. One order can hold every recording for the production, with one grant that states how much may be spent.

## Interface

- `production.order(requests, label=)` returns an order, `order_19`, with its parts, reuse, estimate, suggested reserve and expiry. `project.orders`, `project.order(id)`.
- `cue budget [MICROS]` shows or sets the project's limit.
- `cue grant ORDER --reserve MICROS --reason TEXT [--unpriced MICROS] [--expires TIME]`.

## Added

### CUE-582
An order MUST freeze its requests with the model, the provider, the exact text and the references of each. Every part has an ID, `part:p_28`. Repeated requests are one part.

### CUE-583
A part MUST be sent only while it matches the committed project and its order hasn't expired. If a change makes one part out of date, the others can still be sent. A script that has staged edits which change a part returns an estimate without an ID, and says to apply the change first. An order expires after seven days.

### CUE-584
`cue budget` MUST show the limit, confirmed charges, holds, what is available and any overrun, in whole micros. The limit starts at zero. Setting it to zero stops new purchases and keeps every hold and charge.

### CUE-585
A grant MUST cover one order with its exact parts and references, up to the reserve, until it expires. It never sends anything, and scripts can't create one.

### CUE-586
A grant MUST be refused when the reserve is below the estimate, more than is available, or the order has expired or none of its unsent parts still match. The error says which. A part without a price needs `--unpriced MICROS`, the amount to hold for each such part.

### CUE-587
Withdrawing permission for a reference MUST stop every order that contains it, also after a grant and also if the same recording is permitted again. Other orders stay valid.

### CUE-588
`production.order` MUST work only in `cue run`, and `cue eval` refuses it. A run that fails leaves no order. Preparing an order takes no hold and changes nothing in the production.

### CUE-589
Each part MUST have its own hold. It is the part's suggested reserve, reduced toward its estimate by the same share for every part when the grant is smaller than the sum. A part without a price holds the amount given for it. When a part is sent, confirmed charges and open holds under the grant MUST NOT exceed its reserve. The order shows each part's hold.

### CUE-590
A new grant for the same order MUST replace the earlier one. It covers only the parts that were never sent, and its reserve is compared with their estimate alone. Holds and charges of parts already sent stay as they are. Without `--expires`, a grant lasts as long as its order. Switching to the consultative policy ends every open grant.

## Modified

## Removed

## Decisions

- A job can't be ordered if its estimate or suggested reservation doesn't fit the integer micros range.

- An order's total counts only new work. Reused recordings and duplicates may show their price but add nothing.

- Requests with the same digest are bought once.

- The expiry of an order stops new submissions only. Its frozen requests can still be inspected.

- Available funds are the limit minus confirmed charges and outstanding holds, and never below zero. An overrun is the part of a job's confirmed charge that exceeds its hold.

- A grant freezes the exact requests, provider, attachments and the permission revision of each attachment. It is no longer valid from the moment of its deadline.

- Buying a request that has no usable price requires explicit acknowledgment and a positive reservation.

- A Go host can supply historical rate availability by provider and model through `cue.RunWithRates`. A nil callback uses built-in rates. An order freezes this availability when prepared, while range checks and spending controls still apply.

- Block new orders while a provider cost is unsettled and has no hold.

- Warn about an outdated supplier but don't block the order. Cue can't check offline whether the provider would accept it.

- The first occurrence of a request digest supplies the part's scene, job, and references. The part keeps that identity when the order is inspected later.

- Round each proportional hold down to whole micros. Any remainder stays unallocated within the grant.

## Notes

Preparing an order stores it at once, outside any change, because it commits nothing about the production. A change that hasn't been applied expires after seven days, and so does an order. The old limit of one hour was too short to authorize and record a long production.

The offline evals exercise CUE-582 through CUE-590 through `cue.RunWith`, `cue.RunWithRates` and independent Cue processes. The targeted baseline run compiled and produced at least one behavioral failure for every assigned ID. It reached the missing `production.order`, `project.orders` and `budget` operations. The CUE-018 help and CUE-383 unknown-command probes passed with `budget` and `grant` absent. The existing downstream gates for CUE-555, CUE-572 and CUE-573 remain in place.

The `submit-orders` help gate covers `Test_CUE_582_VerifiedRecordingIsReusedWithoutNewEstimateOrReserve`, `Test_CUE_583_SubmitSendsOnlyCurrentPartsAndRefusesAtOrderExpiry`, `Test_CUE_585_SubmitRefusesAfterGrantDeadlineAndDoesNotUseAnotherOrdersGrant`, `Test_CUE_587_SubmitCannotUseWithdrawnPermissionAfterReauthorization`, `Test_CUE_589_SubmitTakesExactlyTheAllocatedHoldsWithinTheGrant`, `Test_CUE_590_RenewalCoversOnlyThePartNeverSentAndRetainsTheEarlierHold` and `Test_CUE_590_PolicySwitchEndsAllExistingGrantsBeforeSubmit`. The `sync-charges` help gate covers `Test_CUE_584_ZeroBudgetKeepsAnOpenHoldAChargeAndItsOverrun` and `Test_CUE_589_ConfirmedChargeReducesRoomForUnsentHoldsUnderTheGrant`. These cases use a recording transport that returns a checked-in synthetic MP3 and rejects unexpected provider traffic. They run when their respective prerequisite becomes available and thereafter.

Verified the inputs through public compilation and planning. Different scene and job IDs produce the same bell request digest with identical model input. The two priced effects produce estimates of 1000 and 2000 micros and suggested reserves of 1500 and 3000 micros. The independent speaker's request stays eligible when the Keeper permission is withdrawn. Separate oversized cues exercise estimate overflow and a representable estimate with an overflowing suggested reserve. The original `--unpriced` case still checks positive whole micros on a priced order and verifies its known holds. An outdated pinned supplier and an unsettled cost without a hold have no public setup path on this baseline.

The audit found that all supported routes have built-in historical prices and the earlier eval never prepared an unpriced part. The new active CUE-586 and CUE-589 evals mark the OpenRouter Drama rate unavailable for two distinct performances with the public Go dependency. The two OpenRouter Seed effects retain their built-in estimates. The evals assert refusal when the acknowledgment is omitted, when the reserve falls one micro below the priced estimates plus both unpriced amounts, and when it exceeds the budget. They also assert two independent 417-micro holds, proportionate priced holds at two reserves, and no funds committed by the grant itself. A separate eval verifies that a missing rate cannot make an overflowing reservation orderable. These fixtures and compile checks reached the missing order operation in the targeted baseline run.

`packages/cue/internal/command/historical_rates.go` is the disposable forwarding stub. The implementation can connect it to the command and order logic under `packages/cue/internal/` without editing the public Go interface. The eval transport rejects every provider request.

The implementation replaced the forwarding stub and stores orders with frozen requests in the transaction that publishes a successful run. Grants keep immutable part allocations and supersede the previous grant in one transaction. Order reads participate in saved-change dependency checks. The public Go interface and frozen evals were unchanged.

With CGO disabled and provider keys unset, focused CUE-018, CUE-383, CUE-399, CUE-402, CUE-555, CUE-572, CUE-573, and CUE-582 through CUE-590 evals passed. Cases gated on `submit` or `sync` still skip. A separate offline check across CLI processes verified reordering from persisted request objects, a proportional allocation with a product larger than 64 bits, stale saved changes after a replacement grant, permanent policy invalidation, and a saved change that reads orders from the same run.

## Provenance

- evals 2027-01-01T09:56:07.235087584Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=866 failing=17 passing=836
- audit 2027-01-01T09:56:36.592336047Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T10:10:45.359494519Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=873 failing=0 passing=860

## Audit

No findings; checked CUE-582, CUE-583, CUE-584, CUE-585, CUE-586, CUE-587, CUE-588, CUE-589, CUE-590
