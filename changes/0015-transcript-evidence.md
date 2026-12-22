---
module: cue
---

## Motivation

Transcription is optional. Spelling disagreement should lead the director to audio evidence.

## Interface

cue import transcript FILE --take ID; cue review take:ID --diff; cue show alignment:ID. Accept JSON audio_sha256 and ordered segments with start_ms, end_ms, text.

Use cue compare VOICE with two multivoice takes, a generation reference and no listening reference. Include overlapping speakers, a longer clean passage and a separate untimed scene. Repeat with an explicit range. Confirm the reference, order, labels, skips, overrides and absence of new permission or verification.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:transcript-evidence-alignment
Bind a transcript to the exact take. Map normalized words back to ordered dialogue cues, retaining segment times, unmatched text and estimated status. Reject wrong digests, contradictory ranges and out-of-bounds times. Repeated phrases MUST keep distinct positions.

### new:transcript-evidence-differences
Show substitutions, omissions and additions with surrounding script, speaker and playable windows. Multiple cues inside one segment MUST be identified as approximate. Neither text equality nor discrepancies may record verification or failure. With no transcript return explicit untimed matches and working manual review.

### new:transcript-evidence-continuity
With just a voice ID, comparison MUST offer a representative excerpt per active speaking scene. Prefer explicit selections, then confirmed lines, then aligned estimates favoring sustained speech with little overlap. Label approximate ranges, report skipped scenes and allow manual replacement. Never upgrade transcript evidence to confirmed timing.

## Modified

## Removed

## Decisions
