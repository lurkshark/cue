---
module: cue
phase: applied
run: 20261231T001345-056fb27f4ecb30d2eb48f9d7
---

## Motivation

The 27-scene production ended with a coda that starts 950 ms after the last spoken scene. A program sound can be placed at a fixed time or relative to a scene's start, but not its end. If the last scene is recut, the coda overlaps the ending or leaves too long a pause, and the director has to work out its position again. A closing score or a sound between scenes should follow the end of the scene it belongs to.

## Interface

A placement in a program edit accepts `anchor`, either `"start"` or `"finish"`, next to `chapter` and `offset_ms`. This covers `Program.edit`, `Program.at` and `Program.set_edit`.

## Added

### CUE-342
A program placement with `anchor: "finish"` MUST start `offset_ms` after the end of its chapter, or before it if the offset is negative. The end is the chapter's `end_frame` in the manifest, including when the next chapter overlaps it. Program placements, gaps and the master don't move it. A sound that ends after the last chapter extends the program, as it does today.

### CUE-343
When a gap, an overlap, the order or the length of a chapter changes, a placement anchored to a finish MUST keep its offset from that chapter's end. If the chapter's own dry audio changed, the placement needs a current dry pin first, as one anchored to a start does.

### CUE-344
Without `anchor`, or with `"start"`, a chapter placement MUST behave as before. Saved edits keep their digests, renders, reviews and approvals, and an edit read back has `anchor` only if the placement uses `"finish"`.

### CUE-345
Another value for `anchor`, or `anchor` together with `at_ms`, MUST fail with `INVALID_PLACEMENT`. So does an offset that starts the sound before the program does. The saved edit is unchanged.

### CUE-346
`cue api Program` and `cue help assemble` MUST explain how to place a closing sound after the last scene with `anchor: "finish"`.

## Modified

## Removed

## Decisions

- anchor-to-finish: The value is `finish` because layered drafts already use `start` and `finish`.
- anchor-to-finish: The mix plan file proposed in #51 is left out. Scripts already set scene gain, fades, gaps, placements and the loudness target, and a second format would have to repeat their rules.

## Notes

From issue #51. In a test, a sound placed 950 ms after the end of a two-scene program extended it to the sound's last frame, and program checks already report loudness for each chapter. Trailing silence, gain suggestions and level changes between scenes are left out.

`resolveProgramPlacements` in `project/program.go` adds the offset to the chapter's start frame. `programPlacement` in `project/program_edit.go` is what a saved edit contains, so a new field must be omitted when it isn't used, or old edits get a new fingerprint. `delivery_handoff.go` and `program_repair.go` also read a placement's chapter.

The public evals in `packages/cue/evals/anchor_to_finish_test.go` failed on the pre-implementation code with `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off GOSUMDB=off go test ./packages/cue/evals -run '^Test_CUE_34[2-6]_' -count=1`. CUE-342 and CUE-343 rejected valid finish placements. CUE-344 rejected an explicit start on a saved edit with an approved and reviewed delivery. CUE-345 rejected the valid control that resolves one frame after the program starts, after reporting the expected errors for invalid edits. CUE-346 found missing finish instructions in both help surfaces. A temporary Go overlay using supported start-relative timings passed the fixture checks for the overlap, gap, reorder, dry pin refresh, delivery history and rejected-edit cases.

CUE-342 through CUE-345 can use the existing writable `packages/cue/internal/project/program_edit.go` and `packages/cue/internal/project/program.go` paths for validation, saved edit readback, dry pin checks and frame resolution. CUE-346 can use `packages/cue/internal/hosted/registry.go` and `packages/cue/internal/entry/workflow_help.go`. The public command entry point needs no stub.
## Audit

No findings; checked CUE-342, CUE-343, CUE-344, CUE-345, CUE-346
## Provenance

- evals 2026-12-31T00:21:39.393728951Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1773 failing=7 passing=1766
- audit 2026-12-31T00:22:01.891142846Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T00:26:20.518280418Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1773 failing=0 passing=1773

