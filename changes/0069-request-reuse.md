---
module: cue
---

## Motivation

The producer needs to see why a take is current and why another needs recording.

## Interface

cue plan SCENE, cue check SCENE, cue import receipt FILE --take ID, project.impact(), cue status. Receipt includes canonical request, provider identity and audio digest.

Preview a change to the reading of a place name in a layered scene with four independent sound jobs. Check a single changed performance, four reusable jobs, affected approval tokens and no mutation. Compare the result after applying, then preview removal.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### new:request-reuse-matching
Cue MUST match a compiled request and recording only after recomputing request and byte identities and checking decode. Report per-job matched, missing, stale and invalid distinctly. An external take without a receipt stays playable and unassessed for remote reuse. Reject mismatched receipts without binding them.

### new:request-reuse-reuse
Reverting a prompt MUST rediscover an intact matching earlier recording. Detect identical jobs across scenes without duplicate work. Changing a listening sample or local edit leaves request identities unchanged. Changing a permitted generation attachment MUST list only dependent speakers, scenes, recordings and downstream review impact. Withdrawing permission blocks fresh compilation for dependent roles. Preserve existing takes and historical receipts without treating them as current authorization.

### new:request-reuse-glossary
For compiled jobs, setting or removing a pronunciation MUST preview the exact changed and reusable requests by job and the associated approval and review impact. Unaffected sound jobs remain reusable. An unchanged spoken result preserves the request. Report conflicts between pronunciation and acting tags before applying.

## Modified

## Removed

## Decisions
