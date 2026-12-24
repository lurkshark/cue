---
module: cue
phase: applied
run: 20261222T182514-403462f0e8cab95aada3f7ac
---

## Motivation

Night Shift needed an indoor chime to sound like the same chime heard from the stairwell.

## Interface

cue treat FILE SETTINGS.json --out NEW.wav; audio.treat(**settings). Shared gain_db, pan and acoustics settings.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-109
Apply fades and linear gain first, then optional highpass_hz and lowpass_hz on both channels. Verify measurable rejection of below-band and above-band tones and preservation of in-band content. Bypass MUST preserve the dry signal. Reject nonfinite, inverted and out-of-band settings before output.

### CUE-110
Scale stereo difference with width from 0 to 2, preserving the midpoint. Pan from -1 left to 1 right attenuates the opposite channel. Optional acoustics.end_pan MUST sweep linearly over the direct signal. Report invalid ranges and preserve the input.

### CUE-111
Apply up to twelve nonrecursive returns from filtered mono before direct panning, with independent pan, negative gain, optional low-pass and 1–500 ms delay. Preserve direct onset and include the final tail. A single impulse MUST produce returns at the exact frames. Hosted and file versions MUST agree.

## Modified

## Removed

## Decisions

- The file settings object and the keyword settings to `audio.treat(source, **settings)` share `fade_in_ms`, `fade_out_ms`, `gain_db`, `pan`, and `acoustics`. The `acoustics` object contains `highpass_hz`, `lowpass_hz`, `width`, `end_pan`, and `reflections`, whose entries use `delay_ms`, `gain_db`, `pan`, and optional `lowpass_hz`.
- Omitted filters bypass processing. An explicit cutoff must be strictly between zero and Nyquist, and a two-cutoff band must have a strictly lower high-pass cutoff. Pan uses linear stereo balance with unity gain on the favored channel.
- Cutoffs use first-order filters on the 48 kHz working clock. Reflections are delayed copies of the filtered source extent, so the output ends after the source's final frame plus the longest configured delay.
- Room treatment rounds and saturates the summed result once for PCM16. The standalone receipt reports clipping, and a one-frame direct signal uses the starting pan.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./packages/cue/evals -run '^Test_CUE_1(09|10|11)_' -v` built the evals and failed at runtime for all three IDs. CUE-109 reached `cue treat` with dry and band-filter settings, and CUE-111 reached it with twelve valid returns. Both got `USAGE` from the absent command. CUE-110 reached the hosted sweep after importing a synthetic take and got `SCRIPT_FAILED` because the `audio` family has no `treat` member.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify room-treatment` passed the evals phase. The existing B02 case-count warnings remain for CUE-005, CUE-013, CUE-018, and CUE-060.
- The implementation-writable command routes are in `packages/cue/internal/entry/run.go` and `help.go`. The hosted binding and API registration can extend `packages/cue/internal/hosted/audio.go` and `registry.go`. The shared processing can live in `packages/cue/internal/media/` alongside `audio_value.go` and `wav.go`, and file output can use `packages/cue/internal/project/export.go`. The retained facade compiled and provided fail-first evidence without a stub.
- `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./packages/cue/evals -run '^Test_CUE_1(09|10|11)_' -v` passed all nine room-treatment evals, including sample equality across file and hosted outputs.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify room-treatment` passed the implementation phase. The existing B02 case-count warnings remain for CUE-005, CUE-013, CUE-018, and CUE-060.
- An offline executable smoke check verified matching help forms, the runnable `audio.treat` example, 24 kHz mono conversion and delayed extent, refusal to overwrite a WAV, and `LIMIT_EXCEEDED` when a reflection delay exceeds the hosted scratch budget.
## Audit

No findings; checked CUE-109, CUE-110, CUE-111
## Provenance

- evals 2026-12-22T18:31:29.294441Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=751 failing=36 passing=713
- audit 2026-12-22T18:32:19.627413Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T18:40:20.889778Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=751 failing=0 passing=749

