---
module: cue
phase: applied
run: 20261222T181120-dce39ad20884303ce77a0760
---

## Motivation

A discarded garden take supplied the missing sword sound in a later scene.

## Interface

cue sound ID FILE_OR_REF [START_MS END_MS], cue sounds, cue show sound:ID, project.sound(id).audio and project.add_sound(id,audio).

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-107
Import MUST capture an immutable whole recording or exact selected excerpt as a reusable stereo asset with source hash, span, sample count, ID and output digest. Allow extraction from a superseded recording. Validate duration and non-silence. Never alter the original.

### CUE-108
List, listen, inspect and export by stable ID across sessions. Hosted creation MUST obey preview and atomic apply. Reject colliding IDs, invalid ranges or damaged media. A later source edit MUST leave a stored extraction playable.

## Modified

## Removed

## Decisions

- Sound import and inspection expose `ref` as `sound:ID`, the WAV `digest`, and `sample_rate`, `channels`, and `frames` on the stereo working clock. `cue sounds` returns summaries under `sounds` in creation order.
- For a file or retained recording, `source_digest` identifies the original bytes. `source_sample_rate`, `source_start_frame`, and `source_end_frame` describe the half-open selection on its decoded clock, with the rounded-up EOF time resolving to the last frame boundary.
- Reuse `SILENT_AUDIO` for a silent selection and `STALE_AUDIO_SOURCE` for damaged retained source or sound bytes. A retained-media diagnostic names the affected reference.
- A hosted extraction records the input Audio value's source digest and selection bounds on its source-aligned 48 kHz working clock. The saved sound's Audio starts at frame zero and uses the saved WAV digest.
- Saving a sound advances the project content revision. Hosted preview lists staged references under `impact.added_sounds`. Hosted apply follows run authority and commits library additions with its receipt. Proposal mode requires sound additions to be committed in a separate run.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./packages/cue/evals -run 'Test_CUE_(107|108)_' -v` built the evals and exercised the retained facade with synthetic PCM and offline transport. CUE-107 reached `cue sound` and returned `USAGE` after the caller-path and superseded-take fixtures initialized. CUE-108 reached the hosted runtime and returned `SCRIPT_FAILED` at `project.add_sound`, which is absent. The CLI help and API topic queries also reached their public lookup paths and reported the missing entries.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify sound-library` passed the evals phase with 693 passing cases, two skips, and 14 expected failures across CUE-107 and CUE-108, including parents of failed subtests. Existing B02 warnings remain for CUE-005, CUE-013, CUE-018, and CUE-060.
- Implementation can add sound command routing and help in `packages/cue/internal/entry/run.go`, `listen.go`, and `help.go`, and use the media window and WAV code in `packages/cue/internal/media/`. The retained media and export helpers in `packages/cue/internal/project/media_store.go` and `export.go` can support durable bytes. The hosted boundary is in `packages/cue/internal/hosted/registry.go` and `audio.go`, with staging and transactional persistence in `packages/cue/internal/project/working_copy.go` and `run_commit.go`. These files are implementation-writable. The public facade built without a stub.
- `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./packages/cue/evals -run 'Test_CUE_(107|108)_' -v` passed all seven top-level sound-library evals and their subtests with synthetic PCM and offline transport.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify sound-library` passed the implementation phase. Existing B02 warnings remain for CUE-005, CUE-013, CUE-018, and CUE-060.
- An offline executable smoke test with synthetic PCM forced a media failure on the second sound during apply. It confirmed rollback of the first WAV, catalog rows, and revision, then confirmed a successful retry and recovery of the same receipt after another import. It also verified exact stereo playback, protected-path rejection, and consultative apply authority.

## Audit

No findings; checked CUE-107, CUE-108
## Provenance

- evals 2026-12-22T18:16:42.786064Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=709 failing=14 passing=693
- audit 2026-12-22T18:17:32.088503Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T18:25:14.180085Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=713 failing=0 passing=711

