---
module: cue
---

## Motivation

Losing a response or process after spending must not create a second order.

## Interface

cue recover JOB, cue jobs, cue next and cue submit. Exercise a stopped process and a lost response via public invocations.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### new:interrupted-orders-uncertain
On ambiguous timeout, transport error or invalid delivery Cue MUST retain the attempt and hold as uncertain, expose recovery instructions and block duplicate submissions. Distinguish provider HTTP rejection evidence from connection failure. Do not assume a zero charge or retry an ambiguous POST.

### new:interrupted-orders-resume
If local receipt and bytes are complete but ready status was interrupted, recover MUST validate the saved request, digest, decode and remote identity before atomically marking ready without a network call. Reject missing, partial or mismatched evidence and keep the hold. Repeating recovery is idempotent.

## Modified

## Removed

## Decisions
