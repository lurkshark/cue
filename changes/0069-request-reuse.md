---
module: cue
---

## Motivation

The producer needs to see why a take is current and why another needs recording.

## Interface

cue plan SCENE, cue check SCENE, cue import receipt FILE --take ID, project.impact(), cue status. Receipt includes canonical request, provider identity and audio digest.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### new:request-reuse-matching
Cue MUST match a compiled request and recording only after recomputing request and byte identities and checking decode. Report per-job matched, missing, stale and invalid distinctly. An external take without a receipt stays playable and unassessed for remote reuse. Reject mismatched receipts without binding them.

### new:request-reuse-reuse
Reverting a prompt MUST rediscover an intact matching earlier recording. Detect identical jobs across scenes without duplicate work. Changing a listening sample or local edit leaves request identities unchanged. Changing a permitted generation attachment MUST list only dependent speakers, scenes, recordings and downstream review impact.

## Modified

## Removed

## Decisions
