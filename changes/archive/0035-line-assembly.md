---
module: cue
phase: applied
run: 20261222T160000-7959a4d6f37265c9c14c7fed
---

## Motivation

Short pieces may arrive as separate line readings instead of one full performance.

## Interface

cue render --lines PLAN --out FILE and cue check --lines PLAN outside a project. Accept a JSON object containing a boolean draft flag and an ordered lines array. Each line has speaker, text, take, trim_head_ms, trim_tail_ms, gap_ms, crossfade_ms and gain_db.

Use cue check --lines --source FILE to obtain an editable draft plan on stdout. Feed the plan back to the ordinary line checker and renderer. Exercise blank paragraphs, CRLF, two missing files, a draft with all files present and the same finished plan. Set draft to false explicitly once the text is ready.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-089
Resolve takes relative to the supplied plan. Decode mixed mono and stereo WAV and MP3 at differing sample rates. Check MUST return per-line source identity, effective spans and total duration after trims, spacing and fades, plus peak, without writing output. Reject missing files, an entire trimmed line or conflicting gap and crossfade on one boundary.

### CUE-090
Render MUST use the checked order and gains and produce a new 24 kHz mono PCM listening copy. Refuse clipped results and crossfades beyond either available side. Preserve the destination and all inputs on failure.

### CUE-091
Preparing prose MUST create one ordered narrator line per nonempty paragraph with distinct suggested take paths. Preserve punctuation and mark the plan as a draft. Checking an unfinished plan MUST list all missing or empty takes together and show draft status. Block rendering until the draft flag is cleared and every line is available. Keep one line-plan format.

## Modified

## Removed

## Decisions

- `gap_ms` and `crossfade_ms` apply before the line that contains them. Crossfades use the existing equal-power default.
- The check receipt reports `draft`, `sample_rate`, `duration_ms` rounded up, and linear `peak` before PCM encoding. Its ordered `lines` entries give the original file-byte `source_digest`, `source_sample_rate`, and half-open `source_start_frame` and `source_end_frame` in the decoded clock, plus `output_start_frame` and `output_end_frame` on the 24 kHz output clock shared with render.
- A prepared plan uses narrator speakers, distinct relative suggestions for take paths, and zero trims, gaps, overlaps, and gains. The plan requires an explicit boolean `draft`, and checking a draft with all takes available returns measurements and `draft: true`.
- Missing files, zero-byte files, and blank take paths produce `LINE_TAKES_MISSING`. Check returns the draft status and an ordered `missing` array with each one-based `line` number and its authored `take` value.
- Invalid plan fields or joins use `INVALID_LINE_PLAN`. Rendering an otherwise ready draft returns `LINE_PLAN_DRAFT`, and render reuses `MIX_OVERLOAD` for clipping and `AUDIO_OUTPUT_EXISTS` for an occupied destination.
- Omitted trim, gap, crossfade, and gain fields default to zero. Trims round up to whole source frames, and stereo takes are averaged before gain and crossfading.
- A gap on the first line inserts leading silence. Each crossfade uses the available frames of its two adjacent lines, excluding frames already used in an earlier crossfade.
- Prepared paragraphs join wrapped lines with a space and suggest `takes/line-001.wav` and subsequent numbered paths. A take that decodes to zero frames is empty.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test -v -count=1 ./packages/cue/evals -run '^Test_CUE_0(89|90|91)_'` compiled and ran through the retained command boundary. All five new top-level evals failed on the existing `USAGE` response to the line-assembly arguments, with a runtime failure for each assigned ID.
- `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./... -skip '^Test_CUE_0(89|90|91)_'` passed the existing regression suite. `CGO_ENABLED=0 GOPROXY=off fireweed verify line-assembly` passed the evals phase with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- Implementation can route both standalone commands before project discovery in the writable `packages/cue/internal/entry/run.go`, with help in `help.go` and plan preparation and validation alongside the command handlers. The writable `packages/cue/internal/media/` package has decoder, resampling, peak, and WAV-writing helpers in `listen.go`, `mix.go`, `wav.go`, and `mp3.go`. The existing facade supplies the fail-first behavior, so no stub is needed.
- Implementation passed all five line-assembly evals with `CGO_ENABLED=0 GOPROXY=off go test -v -count=1 ./packages/cue/evals -run '^Test_CUE_0(89|90|91)_'`. The complete offline regression suite passed with `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./...`.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify line-assembly` passed the impl phase with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
## Audit

No findings; checked CUE-089, CUE-090, CUE-091
## Provenance

- evals 2026-12-22T16:05:42.06632Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=616 failing=12 passing=599
- audit 2026-12-22T16:06:06.506367Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T16:11:59.535888Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=616 failing=0 passing=611

