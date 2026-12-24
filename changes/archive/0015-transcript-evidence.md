---
audit_rounds: 1
module: cue
phase: applied
run: 20261222T110846-149c8f8aa12d0f84a6a6ccdd
---

## Motivation

Transcription is optional. Spelling disagreement should lead the director to audio evidence.

## Interface

cue import transcript FILE --take ID; cue review take:ID --diff; cue show alignment:ID. Accept JSON audio_sha256 and ordered segments with start_ms, end_ms, text.

Use cue compare VOICE with two multivoice takes, a generation reference and no listening reference. Include overlapping speakers, a longer clean passage and a separate untimed scene. Repeat with an explicit range. Confirm the reference, order, labels, skips, overrides and absence of new permission or verification.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-041
Bind a transcript to the exact take. Map normalized words back to ordered dialogue cues, retaining segment times, unmatched text and estimated status. Reject wrong digests, contradictory ranges and out-of-bounds times. Repeated phrases MUST keep distinct positions.

### CUE-042
Show substitutions, omissions and additions with surrounding script, speaker and playable windows. Multiple cues inside one segment MUST be identified as approximate. Neither text equality nor discrepancies may record verification or failure. With no transcript return explicit untimed matches and working manual review.

### CUE-043
With just a voice ID, comparison MUST offer a representative excerpt per active speaking scene. Prefer explicit selections, then confirmed lines, then aligned estimates favoring sustained speech with little overlap. Label approximate ranges, report skipped scenes and allow manual replacement. Never upgrade transcript evidence to confirmed timing.

## Modified

## Removed

## Decisions

- Transcript import takes the bare take ID and returns a showable alignment in `ref`. Alignment reads return the take ref in `take`, the original audio digest in `audio_sha256`, the ordered input `segments` and any unmatched transcript passages in `unmatched_text`.

- Alignment and diff receipts expose ordered `matches` with `cue`, the bare `voice` ID, canonical `script_text` and `timing`. Estimated matches include `start_ms` and `end_ms` in the original take clock. Untimed matches omit those bounds or return null.

- Diff receipts use `take` and `audio_sha256` for source identity. Each entry in `differences` includes the `kind` (substitution, omission or addition), cue and voice, the respective words in `script_text` and `transcript_text`, and runnable `listen_args` for compact playback. With no transcript, `next_args` opens ordinary take review.

- Compare exposes timing on performance clips as `estimated`, `confirmed` or `explicit`. The `skipped` array identifies each skipped scene and its reason. Explicit cue selectors retain their existing scope and replace the automatic selection for the query.

- Transcript inputs bind to a performance take and the scene document current at import. Identical retries reuse the current alignment, and older references remain readable after scene edits or later imports. Import and review evidence use the current content revision.

- Segment ranges may meet at a boundary. Estimate cue timing by the positions of aligned words within each segment, and center omission playback on the surrounding transcript words.

- Rank estimated excerpts by mapped speech duration with a penalty for segments shared by different speakers and for authored overlap. Break score ties in cue order.

## Notes

- The focused CGO-disabled run compiled and failed all seven new evals across CUE-041 through CUE-043. Transcript import and diff review returned `USAGE`. Independently of transcript import, voice comparison returned no skipped-scene reason for the untimed scene, while the existing explicit range played successfully.

- The existing module evals passed with CUE-041 through CUE-043 excluded. `fireweed verify transcript-evidence` passed in the evals phase with CGO disabled and `GOPROXY=off`. Fireweed reported existing case-count warnings for CUE-005, CUE-013 and CUE-018.

- The confirmed-span priority case uses `cue mark` when that command becomes available. The current-phase comparison exercises estimated ranges, skip reasons and manual overrides through the public command boundary.

- Implementation-writable dispatch, help and review paths are `packages/cue/internal/entry/run.go`, `help.go` and `review.go`. Transcript persistence and matching can live in disposable files under `packages/cue/internal/project/` alongside `catalog.go` and `recording.go`, with representative selection in `voice_comparison.go` and receipts in `internal/entry/compare.go`. The retained interface needs no stub.

- The CUE-042 audit follow-up compares take metadata, take history, and scene status from before any transcript evidence with the same public reads after import and diff review, for identical and differing text. The comparison allows the project revision and navigation to change. The focused evals still fail on the missing transcript commands and skipped-scene reporting, and the prior evals pass offline.

- Implementation verification passed with `CGO_ENABLED=0`, `GOPROXY=off`, and a writable temporary `GOCACHE`. Fireweed reported the existing case-count warnings for CUE-005, CUE-013, and CUE-018. The confirmed-span priority subtest skips pending `cue mark`.

- An offline executable smoke test covered identical import retries, rejection of overlapping ranges, historical alignment reads after a scene edit, compact diff playback from another directory, and explicit replacement of an estimated comparison excerpt.

## Provenance

- evals 2026-12-22T11:15:45.93458Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=253 failing=16 passing=234
- audit 2026-12-22T11:17:13.255237Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T11:19:53.391496Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=253 failing=16 passing=234
- audit 2026-12-22T11:20:40.884834Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T11:30:00.813393Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=254 failing=0 passing=250

## Audit

No findings; checked CUE-041, CUE-042, CUE-043
