---
module: cue
phase: applied
run: 20261222T114154-cc8630c1a6e5a4a380b8b973
---

## Motivation

Matching transcript spellings hid different vowels. The director needs labeled comparisons of the actual audio.

## Interface

cue compare --term TEXT [--at SCENE:CUE:START_MS:END_MS ...] [--page N|--out FILE]. Optional --delivery after publication.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-046
Find every occurrence from canonical text independently of transcript spelling, returning ordered scene, cue, voice, context, identity, timing source and untimed entries. Manual per-cue ranges MUST override transcript estimates. Reject ambiguous or unrelated manual selections.

### CUE-047
A playback request MUST produce a labeled, paged reel or a fresh WAV of available instances, expose skipped instances and guide manual timing for the rest. With no playable matches return the list and recovery instructions. Neither playback nor matching text marks a reading correct.

## Modified

## Removed

## Decisions

- Term comparison uses the glossary's case-sensitive whole-phrase lookup over active canonical dialogue, including drafts. The ordered `matches` array uses the glossary's scene, cue, voice, text, before, and after fields plus a one-based `occurrence` within each cue.

- A match with a selected raw performance identifies it using `ref`, `source_digest`, and `stage`. Timing uses `estimated`, `explicit`, or `untimed`, with `start_ms` and `end_ms` for timed matches. A manual selector must identify a cue with exactly one occurrence and may be supplied once per cue.

- Term comparison uses the batch reel response fields, 180 ms gaps, compact mono pages within the 1 MiB transport limit, and a complete stereo WAV for `--out`. Labels identify the scene, cue, and speaker.

- `skipped` identifies each omitted scene, cue, and occurrence with a reason. Guidance explains how to inspect the audio and retry with `--at`. If every match is skipped, the result still includes the matches and guidance, and an export request creates no file.

- Estimate each occurrence from the transcript words aligned to that phrase's position, including substitutions. An occurrence with no usable aligned frames remains untimed.

- Compact term reel pages cover at most 10 seconds, using the same duration cap as voice comparisons.

## Notes

- The focused Go run compiled and produced fail-first evidence for both IDs. The CUE-046 canonical matching eval and both CUE-047 playback evals reach the existing voice-only `compare` parser and receive `USAGE`. The CUE-047 help eval also fails because the term form is absent.

- The existing Go suite passed with CUE-046 and CUE-047 excluded. `fireweed verify term-reels` passed in the evals phase with the existing case-count warnings for CUE-005, CUE-013, and CUE-018. Verification used `CGO_ENABLED=0`, `GOPROXY=off`, and a temporary `GOCACHE` because the sandbox blocked the default cache.

- Dispatch and help are implementation-writable in `packages/cue/internal/entry/run.go` and `help.go`. Term matching and selected-take timing can live in a new disposable file under `packages/cue/internal/project/` alongside the glossary and transcript code. The term receipt and playback can live under `packages/cue/internal/entry/` using the existing batch reel and export code. The retained facade already builds and needs no stub.

- The focused CUE-041 through CUE-047 evals, `go test ./... -count=1`, and `fireweed verify term-reels` passed with offline Go settings. The Fireweed check reported the existing case-count warnings for CUE-005, CUE-013, and CUE-018.

- A native CLI smoke test verified distinct estimates for repeated words with a transcript spelling substitution, exact compact samples and silence between excerpts, rejection of ambiguous ranges, and no WAV for absent matches or damaged audio.

## Audit

No findings; checked CUE-046, CUE-047
## Provenance

- evals 2026-12-22T11:47:19.244935Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=279 failing=4 passing=272
- audit 2026-12-22T11:47:42.630393Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T11:53:55.454203Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=279 failing=0 passing=276

