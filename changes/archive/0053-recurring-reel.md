---
audit_rounds: 1
module: cue
phase: applied
run: 20261222T213733-1cfe8315760a0ad1b154cd21
---

## Motivation

An editor must recognize a signal across dialogue, untreated samples and different rooms.

## Interface

cue reel FILE SAMPLE [--program MANIFEST] [--match-level] [--out DIR] or cue reel FILE --at MS ... --duration-ms N. Host review.reel and review.compare.

Extract a signal already embedded in one take, then place it twice with different room treatments. Check that one requested comparison yields exactly three occurrences with context, one approximate and two known. Include a similarity hit overlapping a reflection tail.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-132
A matching assembly manifest MUST locate exact occurrences by dry asset identity, with scene and program offsets, applied treatment and requested context. Verify the master digest and chapter bounds. On raw media offer similarity matches explicitly marked approximate. Reject inconsistent supplied manifests.

### CUE-133
Manual positions and labeled audio selections MUST produce the same indexed stereo comparison path. Optional level matching reports gains, preserves relative channels and prevents overload. Hosted before/after comparisons align by placement identity in both manifests or ask for ranges when unresolved. Export only to new destinations.

### CUE-134
For a searchable sample and verified manifest, one reel MUST merge exact placements with approximate waveform matches elsewhere in the program in chronological order. Prefer known placements and suppress approximate hits overlapping their direct spans or tails. Label provenance, times and uncertain matches. If similarity search is unavailable, retain verified placements with a diagnostic. Use the same behavior from hosted code.

## Modified

## Removed

## Decisions

- Sample reels accept `--before-ms N` and `--after-ms N` for half-open context windows around an occurrence, including a known reflection tail before adding the trailing context. Hosted calls use `before_ms=` and `after_ms=`.
- Receipts provide an `occurrences` array in excerpt order with `method` set to `manifest` or `similarity`, program-clock `start_frame`, `direct_end_frame`, and `end_frame`, and `scene` and `scene_start_frame` when mapped to a chapter. Known occurrences include `placement`, `dry_digest`, and room settings in `treatment`, and waveform occurrences include `uncertain`.
- `review.reel` accepts a list of audio values or `(label, audio)` pairs, with optional `match_level=`, or a rendered program Audio and a dry sample Audio for occurrence search. Both `review.reel` and `review.compare` return listenable Audio whose report includes the shared reel `index` and any occurrence or diagnostic metadata.
- `review.compare(before, after, around=ID)` resolves the same bare ID independently on each render, and explicit `before_range=[start_ms, end_ms]` and `after_range=[start_ms, end_ms]` select manual ranges. An unresolved placement uses `REEL_RANGES_REQUIRED` with the placement ID as its subject.
- `reel --out DIR` returns the exported WAV in `path` and uses `AUDIO_OUTPUT_EXISTS` for an occupied destination. An inconsistent supplied manifest uses `INVALID_REEL_MANIFEST` with the manifest path as its subject.
- When the full dry sample cannot fit anywhere in the program, the similarity scan is unavailable even if a trimmed placement is known. Put `SIMILARITY_UNAVAILABLE` and an actionable hint in `diagnostics` alongside the exact excerpts.

- Context defaults to zero on both sides and clips at the source boundaries. The incoming chapter supplies the scene clock for waveform matches that begin in a transition.
- Level matching uses the louder stereo sample peak per excerpt and targets −6 dBFS. Reports give the applied gain and measured headroom. Inline command playback uses the existing 1 MiB reel limit, with a fresh directory export for larger reels.

## Notes

- The public `cue.RunWith` fixture uses two offline stereo chapters and extracts a signal from the second chapter's retained take. The existing `cue windows --sound` verifies a strong waveform hit beyond the foyer placement's direct span, at the separate reflection onset. It also verifies the masked raw fixture produces one uncertain hit.
- The CGO-disabled focused run compiled and exercised CUE-128 through CUE-134. All nine preceding CUE-128 through CUE-131 evals passed. CUE-132 through CUE-134 reproduced fail-first behavior after fixture setup, with `USAGE` from the absent `cue reel` command and located `SCRIPT_FAILED` diagnostics for the absent `review.reel` and `review.compare` methods.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify recurring-reel` passed the evals phase and accepted fail-first evidence for all three IDs. It reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117. `git diff --check` passed.
- Implementation can extend the writable dispatcher and help in `packages/cue/internal/entry/run.go` and `help.go`, with a reel handler alongside `reel.go` and `batch.go`. The writable `internal/hosted/review.go` and `registry.go`, `internal/project/program*.go` and `placements.go`, and `internal/media/reel.go` and `sound_search.go` provide the relevant hosted, manifest, and signal paths. The current facade supplies runtime fail-first diagnostics without a stub.
- Replaced the word-boundary check for the absolute manifest path with exact JSON subject equality in all three rejection cases. Retained the code and absent-destination assertions.

- The first implementation run returned all three expected paths but the matcher rejected the leading slash. The corrected eval still failed on the missing reel command before implementation. An independent re-audit checked the exact manifest paths before the original implementation was restored for verification.

## Provenance

- evals 2026-12-22T21:47:08.868376Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=891 failing=17 passing=874
- audit 2026-12-22T22:00:28.576305Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T22:02:13.085248Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=891 failing=17 passing=874
- audit 2026-12-22T22:02:36.28668Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T22:03:42.388095Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=891 failing=0 passing=891

## Audit

No findings; checked CUE-132, CUE-133, CUE-134
