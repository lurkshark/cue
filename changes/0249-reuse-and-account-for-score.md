---
bases:
    CUE-620: 4df181e1
    CUE-666: db8622dc
module: cue
---

## Motivation

After buying a theme the producer needs to know what it cost, where it plays and whether a new rendition would actually cost more.

## Interface

Use `piece.reuse_take(take)` to retain a matching verified generation on a second piece before selection. Extend existing price sync, missing-recording, damaged-file replacement and delivery evidence to linked score recordings.

## Added

### new:reuse-piece
Plans and submission MUST find intact verified identical requests across scenes' uses, pieces and orders, including restored earlier briefs. Allow reuse on a matching piece without cost, new selection or another provider call. Reject imports as matching receipts. New variations require different generation inputs, such as a new seed on a route that supports it. A different seed is never an identical request.

### new:piece-repurchase
A paid recording with missing or damaged bytes MUST stay blocked with restoration guidance. Require the explicit replacement option, fresh exact grant and existing one-replacement safeguards. After a failed or uncertain attempt settles, a new approved order may buy the request again under the ordinary recovery exceptions. Preserve every old receipt.

### new:score-delivery
Delivery evidence MUST trace each performance and placement to its captured source, take and edit as applicable, including program-only music. Identify the frozen request and part for generated recordings. Treat embedded coverage as editorial judgment. Count each confirmed charge or outstanding hold only once across all uses, even when the same recording is reused by another piece. Preserve the earlier delivery when a selection changes.

## Modified

### CUE-620
`cue sync` MUST report current prices for configured project models including Lyria on either route, beside the historical estimates without changing them. Report USD per track independently of speech rates. Send no project text or audio. A failed price lookup cannot prevent collection or settlement.

### CUE-666
Applying scene reuse MUST select the first take for an empty scene job and preserve an existing selection. Reusing a score recording creates an unselected candidate on the destination piece. Keep selections, edits and approvals independent between targets. Preserve original provenance and never transfer a grant.

## Removed

## Decisions

## Notes

Return to an earlier brief after a replacement, then reuse a verified take on another piece. Compare delivery reports before and after settlement. Include program-only use, damaged source, an unavailable music rate, duplicate digests and a backup whose prior grant cannot submit. For the price catalog see the fal and OpenRouter model listings in the provider changes.
