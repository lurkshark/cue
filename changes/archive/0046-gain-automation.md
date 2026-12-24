---
module: cue
phase: applied
run: 20261222T192715-37ded1ffb7351c71cdef827e
---

## Motivation

Room Tone required lowering a noisy patch without attenuating a replacement placed over it.

## Interface

scene.set_envelopes(master_sha256, intervals), cue mix-check SCENE. Each interval uses start_ms, end_ms, exactly one of mute or gain_db and optional fade_in_ms and fade_out_ms.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-116
Apply envelope gain to the finished dry scene before new placements. Ramp linearly in amplitude from unity to target and back within each interval. Mute reaches exact zero. Outside frames and overlaid sounds MUST be unchanged. Support gain from -96 to +24 dB.

### CUE-117
Reject overlapping or out-of-bounds intervals, incompatible targets and fades longer than the interval. A changed dry digest MUST invalidate affected timings until rechecked. A local replace_ms placement may suppress the original only for a validated span fitting both signals. Guidance MUST warn about dialogue under the patch. Muting a disputed interval or replacing it requires current edit authority before persistence.

## Modified

## Removed

## Decisions

- `master_sha256` identifies the 48 kHz stereo dry master WAV bytes after performance edits and before envelopes and placements. A recheck can bind updated intervals to the digest of the auditioned dry edit.
- Envelope fades reach both endpoints within their fade frames, following the existing linear fade convention. The two fades together must fit inside the interval.
- `replace_ms` counts from the placement's resolved start. It must fit within both the trimmed direct sound and the remaining dry scene, and `mix-check` warns that the original dialogue under the patch can be affected.
- `scene.set_envelopes` replaces the scene's entire interval list. Use `mute: True` for a mute target and an empty list with the current dry digest to clear the envelopes.
- A positive `replace_ms` binds the suppression span to the current dry master digest. After a dry change, reaudition the span and recreate the replacement placement. An omitted or zero duration leaves the placement additive.
- The scene form of `mix-check` returns `master_sha256` for the dry edit and measures the mix when automation is active. `master` continues to export the dry edit.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(116|117)_' -count=1` compiled and exercised `cue.RunWith` using synthetic stereo PCM and an offline transport. CUE-116 and the envelope cases in CUE-117 failed with `SCRIPT_FAILED` because `Scene.set_envelopes` is absent. The valid replacement cases in CUE-117 failed with `INVALID_PLACEMENT` because `Scene.place` rejected `replace_ms`.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify gain-automation` passed the evals phase and accepted the fail-first results. It reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- Implementation can extend the writable hosted bindings in `packages/cue/internal/hosted/placements.go` and `registry.go`, the mix check in `packages/cue/internal/entry/mix.go`, and the PCM processing in `packages/cue/internal/media/`. The writable project files `placements.go`, `placement_store.go`, `working_copy.go`, `run_commit.go`, and `placement_repair.go` can support staged settings, dry identity and timing validation, and repair authority. The retained facade builds without a stub.

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(113|114|115|116|117)_' -count=1` passed through the public Cue boundary. The offline fixtures exercised exact mixed PCM, stale timing and rebind, validated replacement spans, and atomic repair authority.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify gain-automation` passed the implementation phase. The B02 case-count warnings covered CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117. `git diff --check` passed.

## Audit

No findings; checked CUE-116, CUE-117
## Provenance

- evals 2026-12-22T19:34:15.783861Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=787 failing=7 passing=780
- audit 2026-12-22T19:35:02.197388Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T19:44:04.940831Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=797 failing=0 passing=797

