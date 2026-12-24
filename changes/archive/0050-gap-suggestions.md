---
module: cue
phase: applied
run: 20261222T203300-d5c88c7b8706ab80250abca7
---

## Motivation

A director should be able to stage the poker, glass and china without an old edit sheet.

## Interface

cue suggest SCENE [TEMPLATE]; cue audition SCENE DRAFT [CUE] [--at-ms N] [--gain-db N] [--offset-ms N] [--hold-ms N].

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-125
Cue MUST produce a new editable draft from ordered cues, selected recordings and optional bound transcript. Associate effects with preceding dialogue, narrow candidate quiet boundaries using line context, then check local audio. Resolve multiple lines in one segment or mark uncertain. Include room start and explicit score instruction. Work without a previous edit.

### CUE-126
Without timing evidence Cue MUST report candidate silences and ambiguous associations honestly. Honor supplied manual timing overrides, reject stale templates, preserve the previous draft and avoid committing suggestions as verified anchors.

### CUE-127
Audition MUST isolate a requested cue in context or return ordered windows for all cues. Each refinement creates a separate draft. Change only the requested input when refining a boundary, hold, offset or level. Preview frames MUST match the corresponding full draft render. Resizing an inserted effect or offset MUST recompute the gap and move downstream speech once. Preserve independent fixed pauses. Level changes cannot shift speech.

## Modified

## Removed

## Decisions

- `suggest` returns an editable version 1 layered JSON object in `draft` that can be saved for `mix-check`, `render`, `audition`, or reuse as `TEMPLATE`. In script order, `suggestions` identifies each effect by `cue`, its preceding dialogue by `after`, and timing as `estimated`, `uncertain`, or `explicit` for a template override. Report unassigned quiet intervals in `candidate_silences` with `start_ms` and `end_ms` on the selected recording's clock.
- A supplied template retains its explicit gap and layer settings, with digest discrepancies using the existing `STALE_AUDIO_SOURCE` checks. Begin the room layer at chapter zero and give selected music an explicit standalone anchor.
- Layered `audition` returns `windows` for the chosen sound cue or the draft's sound cues in chapter order. Each entry identifies `cue` and uses the existing `output_start_frame`, `output_end_frame`, and stereo playback fields. Refinements return a separate `draft` object. `--at-ms` and `--hold-ms` set the insert gap's original-clock cut and final hold, while `--offset-ms` and `--gain-db` set the selected layer's values.
- Generated cuts require one locally quiet interval between the neighboring line estimates, within 750 ms of the preceding line end. Effects without a unique cut stay unplaced, and their suggestions include the selected sound digest when one is available.
- New music defaults to the end of the dry dialogue timeline. Explicitly timed script pauses are included where their quiet cuts fit the supplied template.

## Notes

- `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(125|126|127)_' -count=1` compiled and ran four top-level evals through `cue.RunWith` using offline synthetic PCM. CUE-125 and CUE-126 reached `suggest` and returned `USAGE`. CUE-127 successfully checked and rendered a layered draft before the current audition route rejected the layered strategy with `INVALID_RECORDING_JOB`. Refinement flags returned `USAGE`.
- `CGO_ENABLED=0 fireweed verify gap-suggestions` passed the evals phase and accepted fail-first evidence for all three IDs. It reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- CUE-125 and CUE-126 can use writable command routing and help in `packages/cue/internal/entry/`, selection and bound transcript lookup in `packages/cue/internal/project/`, and quiet-span measurement in `packages/cue/internal/media/`. CUE-127 can extend `packages/cue/internal/entry/mix.go` and the layered draft and renderer under `packages/cue/internal/project/`. The retained facade compiles without a stub.
- Implementation verification passed with `CGO_ENABLED=0 fireweed verify gap-suggestions`, with the same five existing B02 case-count warnings. Focused CGO-disabled evals for CUE-018, CUE-087, and CUE-118 through CUE-127 also passed.
- An offline CLI smoke test used synthetic stereo PCM to compare three chapter-ordered audition windows with the full render. Two windows replayed by handle in separate processes, and all three matched the corresponding PCM frames exactly. A gain-only refinement preserved the other fields, including authored zero values.
## Audit

No findings; checked CUE-125, CUE-126, CUE-127
## Provenance

- evals 2026-12-22T20:39:32.160072Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=851 failing=9 passing=842
- audit 2026-12-22T20:40:25.27069Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T20:52:48.07384Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=851 failing=0 passing=851

