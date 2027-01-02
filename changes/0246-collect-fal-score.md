---
bases:
    CUE-631: 1bf9a883
module: cue
---

## Motivation

A queued composition may outlive the session that commissioned it. The next session must collect it even if the director has changed the brief.

## Interface

Connect `cue submit` and `cue sync` for fal piece targets to the model-specific queue client. Apply existing spent-part, cancellation, ledger, settlement and recovery rules. Look up the committed piece target when ordering and the frozen target when collecting.

## Added

### new:submit-fal-piece
Submission MUST check the exact grant, deadline, key, committed inputs, digest reuse and available budget before sending. Record a single hold atomically before enqueue. Persist the queue ID even after an interrupted catalog write. Concurrent or repeated submissions cannot enqueue it twice. Never try another provider.

### new:collect-fal-piece
Sync MUST poll the frozen Lyria route even after a provider change or charge settlement. Keep running and retryable collection pending. Report terminal refusal distinctly from unusable completed output. Preserve queue evidence and open holds until settlement. Recover kept audio or IDs after restart without another purchase.

### new:fal-score-candidate
A complete verified nonsilent recording MUST become a score candidate with the actual measured length, original bytes, exact request, piece, part and provider evidence. Keep older-brief results inspectable. Reject damaged or silent results. Never auto-select a score candidate, even the first. Preserve any existing selection.

## Modified

### CUE-631
A finished fal request refused with HTTP 400 or 422 or an explicit terminal generation error MUST be failed with available status and reason. A transient collection error leaves it pending for sync. Preserve the distinction between a pending poll and completed work without usable audio.

## Removed

## Decisions

## Notes

Use the injected transport with one queue POST, pending polls, completion and key-free media. Interrupt after enqueue and after writing bytes. Test a lost reply before saving an ID, a charge settled before collection, a different rate, invalid media and one shared request. Never assume a zero charge.
