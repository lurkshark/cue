---
module: cue
---

## Motivation

A composer choosing OpenRouter needs a complete song and accurate cost evidence even if a stream stops halfway through.

## Interface

Connect the same piece and order lifecycle to OpenRouter's music client. Use `cue submit` to collect the complete MP3 for the authorized part and `cue sync` for recovery and billing. No network in preview or evals.

## Added

### new:submit-openrouter-piece
Submission MUST use only the frozen OpenRouter music request after validating the exact grant, current inputs, deadline, key, reuse and funds. Atomically reserve before sending. A missing key takes no hold. Never send a held part twice or fall back to fal. Unaffected valid parts can continue.

### new:streamed-piece-recovery
A successful stream MUST yield a verified nonsilent candidate with original media, actual duration, request and available generation evidence. A generation ID alone cannot recover missing audio. Keep all candidates unselected even after brief changes. Recover complete kept audio after a failed catalog write. An interrupted, corrupt or text-only stream yields no candidate and stays uncertain. A rejection stays failed. Retain valid IDs and unsettled holds in both cases.

### new:streamed-piece-deadline
A music part whose process stopped before an answer was stored MUST stay pending until the music client's ten-minute deadline has passed, then become uncertain. Speech parts keep their own limit.

### new:music-settlement
A known valid generation ID MUST allow sync to settle a matching charge exactly once, rounding up to USD micros. Never infer a charge or repeat generation to recover missing audio. Missing or conflicting evidence retains the hold until ordinary settlement. Keep successful media playable even without billing evidence.

## Modified

## Removed

## Decisions

## Notes

On January 2, 2027, requests for 45 and 180 seconds produced 43.464 and 180.288 seconds of MP3 audio. Both matching generation lookups reported `total_cost` of $0.10 and the versioned model `google/lyria-4-20261215` for the requested `google/lyria-4`. Test with synthetic media shorter and longer than requested. Measure the recording even when it falls below the planning minimum. Verify settlement by matching generation ID, including when the lookup reports a versioned model and the stream already included usage.

Inject completed and truncated SSE, a split final event, lost connection, invalid audio, HTTP rejection and a charge lookup returning a different ID. Run two competing submissions and restart recovery just before and after the music deadline. Order a second rendition with a new seed and check that it arrives as another unselected candidate without a brief review. Confirm the CUE-617–618 distinction between unavailable charge data and a failed lookup. Never exercise the real service.
