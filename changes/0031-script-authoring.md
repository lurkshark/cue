---
module: cue
phase: impl
run: 20261222T145533-4b1c3716c81086b5ddf4a8e0
---

## Motivation

A fresh director should be able to write a whole scene from source with no intermediate JSON plumbing.

## Interface

cue run with project.set_strategy, project.source, project.add_voice, project.add_scene, scene.set_location, scene.say, scene.effect and scene.pause as in design section 5. Also support filling an existing empty opening draft.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-079
Create a narrator and character, an ordered scene citing a source, location metadata, dialogue with directions, sound cues and pauses in a single invocation. scene.script.summary() MUST reflect staged order, roles and draft blockers. Commands MUST see exactly the applied values after restart. Expose project.retire_scene(id, reason) and project.restore_scene(id, reason) with the same membership rules. project.scenes reflects staged active order. Explicit lookup still finds retired scenes.

### CUE-080
A bad cross-reference, duplicate cue or invalid duration MUST roll back the entire batch. Preview MUST show additions and preserve the existing brief and unrelated scenes. Changing strategy requires revalidation and reports incompatible direction without losing the canonical script.

## Modified

## Removed

## Decisions

- `project.add_scene(id, title=..., source=...)` also fills the existing empty opening draft in place and can set its source explicitly. `scene.set_location(name, exterior=...)` exposes the name through the existing `location` string and preserves the supplied boolean in `exterior` on scene reads.
- `project.add_voice` accepts optional `character` notes. `scene.say(voice, text, id=..., direction=...)` saves direction as the dialogue turn's delivery, and `scene.effect` accepts `duration_ms` and keeps the authored effect name in the cue's `sound` field.
- `scene.script.summary()` exposes ordered `cues` with `id` and `kind`, `roles` as bare voice IDs in first-speaking order, and the staged draft's `blockers`. Preview impact identifies new scene and voice references under `added_scenes` and `added_voices`.
- A scripted strategy change revalidates existing active scripts against the proposed strategy and leaves the frozen brief version intact. A sound cue named `performance` conflicts with the dialogue job in a layered strategy, so the change returns `INVALID_RECORDING_JOB` identifying the cue and preserves the prior strategy and script.

## Notes

- The retained facade already builds. The implementation can add hosted operations in `packages/cue/internal/hosted/registry.go` and files alongside `working_copy.go`, then reuse project validation and persistence in `packages/cue/internal/project/scene_input.go`, `scene_store.go`, `voice.go`, `working_copy.go`, and `run_commit.go`. Strategy lookup and revalidation can use `scene_context.go` and `recording_check.go`. Impact and hosted diagnostics can use `packages/cue/internal/project/impact.go` and `packages/cue/internal/entry/hosted.go`. These paths are implementation-writable and no stub is needed.
- The focused CGO-disabled evals compiled and reached the public facade. CUE-079 failed on missing `project.set_strategy` and `Scene.script`. CUE-080 failed because the missing strategy method prevented valid preview and apply and preempted the expected late validation diagnostics.
- With `CGO_ENABLED=0` and `GOPROXY=off`, the preceding module evals passed and `fireweed verify script-authoring` accepted the fail-first results. Fireweed reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
## Audit

No findings; checked CUE-079, CUE-080
## Provenance

- evals 2026-12-22T15:01:10.54643Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=537 failing=10 passing=523
- audit 2026-12-22T15:01:39.218784Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0

