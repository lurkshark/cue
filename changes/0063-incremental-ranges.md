---
module: cue
phase: impl
run: 20261223T014401-f843535962ee71138342c37c
---

## Motivation

Lowering one recurring effect should leave other chapters and most of its own scene reusable.

## Interface

Program check, candidate previews and full renders with changed gain, pan, filters, reflections, envelopes and placements.

Use a synthetic program longer than three minutes, with a late review window crossing a chapter boundary. Exercise the documented host limit controls with retained audio memory below the full program size. Check both cold and warm samples against a full control render, including the final frames. Keep test data generated locally.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### CUE-156
Expose reused and recomputed frame ranges. An isolated level change MUST reuse unaffected dry chapters and unaffected regions in a long changed chapter. Expand invalidation over old and new spans, fades, dependencies and processing tails. Conservatively render a whole affected chapter when timing changes.

### CUE-157
Warm and bypass renders MUST match for cross-boundary excerpts, overlaps, filter history, ducking and delayed returns. Changing a gap shifts chapter positions without invalidating unrelated dry masters. No proposal, private audition or cache hit may mutate an editorial selection.

### CUE-158
A short audition of a long program MUST succeed within a documented working audio memory budget smaller than the complete decoded program. Use the existing host limits and report peak retained audio bytes for this check. Bound temporary storage and clean up after failure. Preserve absolute frame coordinates and channel identity without requiring a particular buffering algorithm.

## Modified

## Removed

## Decisions

- Program checks, full renders and hosted program-candidate receipts expose `cache.reused_ranges` and `cache.recomputed_ranges`. Each range has half-open `start_frame` and `end_frame` bounds on the 48 kHz clock, local to the chapter when `scene` names a scene reference and absolute on the program clock otherwise.
- Hosted program-audition receipts expose `peak_retained_audio_bytes` as an integer byte count. The existing `CUE_HOST_LIMITS` keys `scratch_bytes` and `audio_frames` remain the controls for scratch and audition limits.

## Notes

- `CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_(156|157|158)_' -count=1` compiled and reached fail-first assertions for all three IDs. CUE-156 reports dry cache hits but omits range data after the isolated level change, the envelope and treatment changes, and the chapter trim. CUE-157 candidate receipts omit cache ranges for both warm and bypass execution. Its private and saved stereo previews match the full bypass render, and the gap change preserves dry hashes and dry cache hits. CUE-158 rejects both bounded auditions at `project.candidate` with `LIMIT_EXCEEDED` for `scratch_bytes`. That early failure also prevents reaching the separate late `audio_frames` rejection.
- The long fixture has six generated 31-second stereo chapters plus one final frame. A 16 MiB scratch limit is below its 35,712,004 decoded PCM16 bytes. The first window crosses the last chapter boundary at 155 seconds. The second includes the final frame. The cleanup eval isolates the temporary directory and playback cache, and checks failed runs for stray files, partial receipts and unchanged selections.
- The implementation-writable paths for rendering, cache ranges and invalidation are `packages/cue/internal/project/program.go`, `program_cache.go`, `program_pcm.go` and `program_artifact.go` in the same directory. Candidate windowing, accounting and receipt handling are reachable through `packages/cue/internal/project/candidate.go`, `program_repair.go` in the same directory, `packages/cue/internal/hosted/candidate.go`, `audio.go` and `limits.go` in that directory, and `packages/cue/internal/entry/hosted.go` and `hosted_results.go` in that directory. The retained command boundary already dispatches these paths.
- `CGO_ENABLED=0 fireweed verify incremental-ranges` passed evals verification. Fireweed reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060 and CUE-117.
## Audit

No findings; checked CUE-156, CUE-157, CUE-158
## Provenance

- evals 2026-12-23T01:53:41.656425Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1029 failing=6 passing=1021
- audit 2026-12-23T01:54:30.526231Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0

