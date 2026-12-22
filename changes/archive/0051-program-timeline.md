---
module: cue
phase: applied
run: 20261222T205248-c251b95b0d8654b646deaeb5
---

## Motivation

Several scenes should play as one stereo drama with reproducible boundaries.

## Interface

cue program --check, cue program, project.program.render(), cue render program and cue show program. Default to ordered active scene mixes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-128
Assemble integrated and layered editions from verified active scene renders in playback order. Accept default gap_ms and per-scene gap_before_ms with zero initial default. Resolve order, leading silence, extensions and end-exclusive chapter frames. Program durations MUST be able to exceed a single-scene audition limit. Use only active scenes. Retiring a chapter leaves prior masters, takes and decisions inspectable. On restoration revalidate dependencies before reuse. An empty roster cannot render.

### CUE-129
Check MUST return deterministic complete-program digest, duration, chapter IDs, dry and rendered digests, input revisions, frame ranges and peaks without registering a delivery. Rendering MUST provide a lossless stereo master and individual chapters. Corresponding PCM ranges MUST match. Reject gaps referencing unknown scenes and oversize RIFF before publishing output.

## Modified

## Removed

## Decisions

- `cue program [--check] [PLAN]` and `cue render program [PLAN]` accept optional caller-relative or absolute JSON with `gap_ms` and `gap_before_ms`, a map from bare scene IDs to whole milliseconds. The same fields are keyword arguments to `project.program.render()`, which returns an Audio value for hosted inspection and audition.
- An omitted gap is zero before the first chapter and uses `gap_ms` between chapters. An explicit override, including zero, takes precedence for its chapter.
- Check returns the manifest at the top level. It includes the complete WAV byte `digest`, `input_revision`, format, extent, peak, and ordered `chapters` with `scene`, `scene_revision`, `dry_digest`, `rendered_digest`, `start_frame`, `end_frame` and `peak`. The dry digest covers the edited dialogue timeline before added sound and mix processing, and peaks use linear full scale from encoded PCM.
- Render returns the exportable master `ref` and `digest`, the check data under `manifest`, and exportable `chapter_artifacts` keyed by bare scene ID. `cue show program` recalls the latest successful CLI program render and its saved input revision.
- Use `SCENE_NOT_FOUND` with the supplied scene ID for an unknown override, `PROGRAM_EMPTY` with subject `program` for an empty roster, and `PROGRAM_TOO_LARGE` with subject `program` for a RIFF size overflow. Reuse the existing source verification diagnostics for stale scene inputs.
- An override for a known retired scene has no effect while that scene is retired. Invalid gap values and malformed plans use `INVALID_PROGRAM_PLAN`. Showing a program before its first saved render uses `RENDER_NOT_FOUND`.

## Notes

- `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(128|129)_' -count=1` compiled and ran five top-level evals. Both IDs reached the existing CLI after fixture setup and failed with `USAGE` because the program routes are missing. A temporary fixture check independently matched the integrated and layered PCM against existing hosted scene renders and confirmed the restored layered scene rejects a damaged selected effect with `STALE_AUDIO_SOURCE`. The fixture check file was removed.
- `CGO_ENABLED=0 fireweed verify program-timeline` passed the evals phase and accepted fail-first evidence for both IDs. It reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- CUE-128 and CUE-129 can use writable routing and help under `packages/cue/internal/entry/`, active-scene mix resolution and artifact export under `packages/cue/internal/project/`, and WAV framing under `packages/cue/internal/media/`. The hosted binding can extend `packages/cue/internal/hosted/`. The retained facade compiles without a stub.
- Implementation verification with `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(128|129)_' -count=1 -v` passed all five program evals. The offline fixtures verified hosted boundary audio, both strategies, export beyond 120 seconds, chapter/master PCM equality, and preservation of the prior render after stale inputs or RIFF overflow.
- `CGO_ENABLED=0 fireweed verify program-timeline` passed the implementation phase. It reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
## Audit

No findings; checked CUE-128, CUE-129
## Provenance

- evals 2026-12-22T21:02:21.834357Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=858 failing=7 passing=851
- audit 2026-12-22T21:03:24.153896Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T21:12:43.159416Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=860 failing=0 passing=860

