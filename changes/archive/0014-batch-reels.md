---
audit_rounds: 1
module: cue
phase: applied
run: 20261222T104923-92220d33243193f5edde4e21
---

## Motivation

Comparing three readings should take one invocation and no manual concatenation.

## Interface

cue listen --batch FILE|- [--page N|--out NEW.wav] [--stereo]; cue compare VOICE [SCENE:CUE[:START_MS:END_MS] ...]. Batch JSON is an ordered array of label, file or ref, start_ms, end_ms.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-038
Build an ordered reel with 180 ms separating clips, return an index mapping each excerpt to source and reel offsets and preserve labels. File and stdin plans MUST agree. Reject missing sources, empty plans, invalid windows or duplicate source selectors without publishing partial output.

### CUE-039
Large inline comparisons MUST page within transport limits with actual offsets and exact next_args. Split long clips without loss, preserve order and never duplicate the source tail. A complete export uses stereo and reports its path. Reject conflicting export and page options.

### CUE-040
Voice comparison MUST include listening references followed by selected performance excerpts for that voice, using explicit ranges first, then confirmed spans. Without listening references, include the current authorized generation sample locally when available. Never infer upload permission from a comparison. Return unresolved lines separately. Offer level matching with per-clip gain and headroom. Leave original audio unchanged.

## Modified

## Removed

## Decisions

- Each plan entry has exactly one `file` or `ref` selector, with no repeated selector keys. Repeating the same selector and window is a duplicate, while distinct windows of the same source are valid.
- Batch results identify `sample_rate`, `channels` and the actual half-open `reel_start_frame` and `reel_end_frame` of the WAV. The `index` entries report `label`, `source_digest`, `source_sample_rate`, `source_start_frame`, `source_end_frame`, and absolute `reel_start_frame` and `reel_end_frame` for the portion included in that result.
- Inline batch and voice receipts use one-based `page` numbers and a default limit of 1 MiB for the whole encoded JSON response. Use `--page N` with the original batch or voice query to reopen a page directly.
- Voice comparison retains the ordered `clips` array with compact WAV playback. Performance clips include the selected take `ref`, `scene`, `cue`, and source and reel frame coordinates with the same names as the batch index, and `unresolved` entries identify the scene and cue.
- The active generation fallback uses the existing local reference excerpt format and reports the incoming source digest. A confirmed cue span must be tied to the selected take, so authored timing and general heard reports do not resolve a cue on their own.
- `compare --level-match` applies preview gain and reports `gain_db` and remaining sample-peak `headroom_db` for each clip. The matching target and algorithm are implementation choices.
- Batch inline pages use up to 20 seconds in compact mono or 3500 ms in stereo. Voice pages use up to 10 seconds on the compact reel clock. Without selectors, compare lists the voice's lines in active, ready scenes in scene and cue order.
- Level matching targets a compact excerpt sample peak of −6 dBFS and uses one gain across all pages of that excerpt. A silent preview reports zero gain and null headroom.

## Notes

- The focused CGO-disabled Go run compiled and produced eight failing evals across CUE-038, CUE-039, and CUE-040. The current CLI rejects batch requests, ranged or paged voice comparisons, and level matching with `USAGE`. A voice with only an active generation reference currently returns zero comparison clips.
- The positive confirmed-span eval uses the public `cue mark` interface when available. That interface is introduced by `verified-anchors`, so the eval skips in this phase. The current-phase eval checks that authored timing and a general heard interval still leave a cue unresolved.
- The existing Go suite passed with CUE-038 through CUE-040 excluded. The boundary hook and `fireweed verify batch-reels` passed in evals with CGO disabled and `GOPROXY=off`. Fireweed reported existing case-count warnings for CUE-005, CUE-013, and CUE-018.
- Implementation-writable dispatch and help live in `packages/cue/internal/entry/run.go` and `help.go`. Batch parsing and receipts can use disposable entry files alongside `listen.go`, with PCM assembly under `internal/media/`. Voice comparison can use `entry/reference.go` and disposable project files alongside `voice_samples.go`, `generation_reference.go`, and `recording_check.go`. No public API stub is needed.
- Corrected the mixed-rate assertion after the implementation block. The 19–26 ms clip spans source frames [304, 416) at 16 kHz and 336 reel frames at 48 kHz. The eval retains the exact source endpoints and converts interior cuts to the source clock. The focused rerun still failed on missing batch and comparison behavior across CUE-038 through CUE-040.
- Restored the saved implementation from Fireweed attempt 1 after independent re-audit of the corrected CUE-038 assertion. Full offline verification passed, including exact mixed-rate source and reel coordinates and file and stdin PCM comparisons.

## Provenance

- evals 2026-12-22T10:57:09.023815Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=237 failing=11 passing=223
- audit 2026-12-22T11:06:16.782789Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T11:06:51.670155Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=237 failing=11 passing=223
- audit 2026-12-22T11:07:44.381342Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T11:08:05.790145Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=237 failing=0 passing=234

## Audit

No findings; checked CUE-038, CUE-039, CUE-040
