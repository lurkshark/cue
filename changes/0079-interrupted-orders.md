---
module: cue
---

## Motivation

Losing a response or process after spending must not create a second order.

## Interface

cue recover JOB, cue jobs, cue next and cue submit. Exercise a stopped process and a lost response via public invocations.

Interrupt after durable receipt and audio storage but before marking ready. Exercise provider ID present, explicitly absent, removed and conflicting. Use an injected transport or a controlled subprocess to simulate interruption deterministically. Keep fault injection out of the production CLI. Assert exact transport counts, retained balance, playability and safe repeat recovery after reopening.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### new:interrupted-orders-uncertain
On ambiguous timeout, transport error or invalid delivery, Cue MUST retain the attempt and hold as uncertain, expose recovery instructions and block duplicate submissions. Distinguish provider HTTP rejection evidence from connection failure. Do not assume a zero charge or retry an ambiguous POST.

### new:interrupted-orders-resume
If local receipt and bytes are complete but ready status was interrupted, recover MUST validate the saved request, digest, decode and all recorded provider identifiers before atomically marking ready without a network call. Reject missing, partial or mismatched evidence and keep the hold. Repeating recovery is idempotent.

### new:interrupted-orders-missing-id
When the response never supplied a generation ID, a complete verified local delivery tied to that attempt MUST recover as playable with billing unresolved. Keep the hold and block resubmission. Distinguish this from an ID removed from a receipt or conflicting with the attempt. Reject inconsistent records without changing the hold. Never invent an identifier.

## Modified

## Removed

## Decisions
