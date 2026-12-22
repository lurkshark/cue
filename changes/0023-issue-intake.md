---
module: cue
---

## Motivation

When listening reveals a defect, the agent should present real choices before acting.

## Interface

cue issue SCENE FILE, cue issues [ID], cue next. JSON includes id, ref, audio_sha256, stage, start_ms, end_ms, expected, observed, evidence, remedies, recommendation and tradeoffs.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### new:issue-intake-record
Cue MUST persist a versioned issue against the exact audio and valid interval with a playable link. Require concrete evidence, expectation and observation, viable choices among edit, regenerate and accept, and a recommendation tied to an offered action. Reject missing rationale, stale audio and invalid times.

### new:issue-intake-handoff
An open issue MUST lead to guidance including the recommended action, comparison of quality, continuity, performance risk and cost, who can decide and which command records it. Preserve separate planned work and open issues. Replaying evidence never selects a remedy. From the first project listening or review response, offer the issue-reporting action with current scene and audio identity when known. Mark missing evidence as input for the listener.

## Modified

## Removed

## Decisions
