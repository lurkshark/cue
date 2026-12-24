---
module: cue
phase: applied
run: 20261222T115355-d136558371ae44b38b8f72c2
---

## Motivation

A lift chime descended instead of rising. A second pair of ears needs more than a general waveform score.

## Interface

cue analyze FILE [START_MS END_MS] [--compare FILE [START_MS END_MS]]; support take refs. Use Point Orra and shifted synthetic signals.

Place a short 1950 Hz tone after 180 seconds in a synthetic stereo WAV. Analyze 180000–180420 ms, checking pitch and absolute range. A bounded query must not require decoding or buffering the entire program.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-048
Cue MUST return the actual measured interval, channel and mono peaks, RMS and bounded quiet spans in the source clock. Compare two unequal ranges side by side. On silence return finite values or explicit absence. Reject invalid ranges before analysis. A bounded window late in a long master MUST work independently of whole-file analysis limits and retain absolute timestamps.

### CUE-049
Cue MUST identify dominant sustained tones in time order with frequency, range and concentration, separating the 880 and 440 Hz example within 3 percent. Suppress invented tones on silence. Report sharp attack candidates with time and rise, grouping a single ringing hit. Distinguish candidates from confirmed sound identity.

## Modified

## Removed

## Decisions

- The primary analysis is returned at the top level. `--compare` adds a second measurement with the same fields under `compare`, and a measurement of a retained take includes its `ref`.

- Measurements use the listening bridge's `source_sample_rate`, `start_frame`, and `end_frame` and its half-open source frame boundaries. `channel_peaks` is in source channel order, while `downmixed_peak` and `rms` use the equal-weight mono mix of the original frames. Levels are linear relative to full scale, and silence allows zero or an explicit null.

- `quiet_spans` and `tones` report half-open `start_ms` and `end_ms` in the source clock. Tones include `frequency_hz` and `concentration` on a scale of zero to one. `attack_candidates` gives `time_ms` and `rise_db`, with guidance to listen before identifying the sound.

- Invalid time bounds return `INVALID_ANALYSIS_RANGE` with the affected file or take as `error.subject`. Validate the syntax and order of both ranges before opening either source.

- Quiet and attack estimates use 10 ms RMS blocks from the louder channel, with quiet below −50 dBFS. An attack candidate rises by at least 12 dB over the preceding 30 ms, reaches at least −40 dBFS, and is grouped with candidates within 60 ms of its onset.

- Tone estimates use the louder channel in each approximately 40 ms Hann-windowed spectrum. A tone needs at least 75 percent of the spectral energy near the dominant peak and consistent pitch over approximately 80 ms.

## Notes

- The focused offline Go run compiled and reached the public facade. Both CUE-048 and CUE-049 failed because the current dispatcher returned `USAGE` for `analyze`. The existing suite passed with the new evals excluded. `fireweed verify signal-analysis` passed in the evals phase with the existing case-count warnings for CUE-005, CUE-013, and CUE-018.

- The 180-second sparse WAV eval checks the requested absolute frame bounds and tone timing, with an allocation allowance below the source PCM size. The allowance catches full-file buffering. A streaming scan can stay within that allowance, so the implementation review still needs to check that bounded WAV analysis avoids decoding out-of-window frames.

- The retained facade already compiles without a stub. Both IDs can be implemented in disposable files under `packages/cue/internal/media/` and `packages/cue/internal/entry/`. The entry package owns dispatch and help, and `packages/cue/internal/project/recording.go` and `reel_sources.go` provide the existing take lookup and opening paths.

- The offline public evals passed for both IDs, including the shifted signals and 1950 Hz late-window allocation check. The Point Orra WAV measured approximately 879.88 Hz followed by 439.71 Hz. A CLI smoke test also analyzed the entire MP3 fixture and located its second tone in a bounded comparison.

- Bounded WAV analysis seeks past the PCM during RIFF inspection and decodes only a section reader over the selected frames. Retained takes also stream their raw bytes through digest verification. Bounded MP3 analysis scans compressed frame headers for duration, then decodes the lead-in and selected interval because decoder state depends on prior frames.

- Full offline `fireweed verify signal-analysis` passed in implementation with the same three preexisting case-count warnings.

## Audit

No findings; checked CUE-048, CUE-049
## Provenance

- evals 2026-12-22T11:59:41.890666Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=298 failing=19 passing=276
- audit 2026-12-22T12:00:09.02169Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T12:07:20.931176Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=298 failing=0 passing=295

