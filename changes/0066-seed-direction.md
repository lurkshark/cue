---
module: cue
---

## Motivation

In Satampra the same actor could occupy a different reference slot in each scene.

## Interface

cue plan SCENE, cue prompts SCENE, cue compile SCENE --out NEW.json, production.compile(scene). Integrated Seed adapter.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### new:seed-direction-timeline
Cue MUST compile exactly one performance job for a ready integrated scene. Render recording constraints, numbered cast and seconds timeline, timed effects, ambience and pauses, and directed dialogue in cue order exactly once. Apply glossary only to speech. Keep music out. Reject ambiguous beat anchors, markup in canonical words and directions splitting a glossary phrase.

### new:seed-direction-binding
Cue MUST assign @Audio1 onward in first-speaking order, each voice once with direction and verified permitted WAV. Recompute slots when speaker order changes. Missing, mismatched, silent or unpermitted references block compilation with the voice ID. Never attach a listening sample.

### new:seed-direction-inspection
Prompts MUST show model-facing text and ordered reference digests without audio data or agent coaching. Explicit compile export MUST include full model inputs, including the reference data. Provider envelopes are a separate concern. plan and hosted values MUST expose an equal stable request digest sensitive to model, route, exact prompt and audio bytes, independent of file location, summary order and guidance. Keep exports local and avoid overwrite.

## Modified

## Removed

## Decisions
