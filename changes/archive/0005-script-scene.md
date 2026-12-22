---
module: cue
phase: applied
run: 20261222T033155-b500160f5ed6071f733155cb
---

## Motivation

Give a new director the ordered script and voice behind one recorded scene, preserving canonical speech separately from performance direction and sound intent (design section 5).

## Interface

Use cue.Run with project resolution as for next. Use one inline JSON argument as data for one scene with one speaker. No editing or generation.

## Added

### CUE-016
After approach, audience and strategy, `cue scene JSON` MUST save a scene with id, voice (id, name and optional character) and ordered nonempty cues (unique id, either speaker matching the voice and text with optional direction, or sound alone). Values are nonblank strings. Success returns exit 0 with project and new revision. `cue show scene` MUST reopen that version with the exact scene object under scene, preserving the original story separately.

### CUE-017
Before scripting, scene-stage next MUST give runnable next_args for scene with an example including speech and sound. After saving and before take import, next MUST return stage take, current project and revision, scene_id, ordered cue_ids and next_args ["import","take","PATH"].

### CUE-018
Malformed JSON, duplicate cue IDs, unknown speaker, ambiguous speech plus sound or empty cues MUST fail with nonzero exit and error.code INVALID_SCENE. An incomplete brief MUST yield BRIEF_REQUIRED and a second valid scene SCENE_EXISTS, both nonzero. Failures MUST preserve revision, guidance and any saved scene.

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T03:32:28.236098Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=18 failing=3 passing=15
- audit 2026-12-22T03:32:34.044946Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T03:33:02.770712Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=18 failing=0 passing=18

## Audit

No findings; checked CUE-016, CUE-017, CUE-018
