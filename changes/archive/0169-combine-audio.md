---
audit_rounds: 1
module: mix
phase: applied
run: 20270101T010413-dd28c9ca0b2ff1808fab68fc
---

## Motivation

A finished scene is dialogue with sounds placed on it, ambience that loops and drops under speech, and separate tracks for delivery. Today a long scene with two distant sounds can fail for lack of memory, and stems need a second route through the code.

## Interface

`Mix` takes a base value and an ordered list of placed sounds and returns a value. Each sound has a start frame, a level, and optional looping up to an end frame, ducking under given intervals and suppression of the base. `Stems` returns one value for each named group and for the whole.

## Added

### MIX-020
A placed sound MUST start at its exact frame, including before other sounds end, and sounds that overlap add up. The result is long enough for the last tail.

### MIX-021
Changing one placed sound MUST change only the frames where the old or the new sound is audible.

### MIX-022
A sound MAY suppress the base for an interval. Exactly that interval of the base MUST be silent, with everything else in the base unchanged.

### MIX-023
A looping sound MUST repeat with equal-power overlaps and end exactly at the requested frame. A loop needs at least three overlap lengths of material, or it fails.

### MIX-024
Ducking MUST lower only its own sound, by the given level, during the given intervals. Breaks shorter than 500 ms are joined. The level starts to fall up to 120 ms before speech and returns over 400 ms.

### MIX-025
Stems MUST all have the same length, and their sum MUST equal the whole mix exactly, sample by sample, when nothing is clipped.

### MIX-026
Reading a mix MUST report where its samples exceed full scale and by how much, and never clip or lower the level silently.

### MIX-027
Memory use MUST depend on the sounds that are heard at the same time, not on the length of the mix or the distance between sounds. A one-hour mix with 200 placed sounds works within 128 MiB.

## Modified

## Removed

## Decisions

- Speech intervals for ducking are found in windows of 20 ms.

- Count overloads as individual channel samples above full scale, measured before PCM16 encoding. Preview audio encodes those samples at the PCM16 limits.

- Normalize a layer's peak on its trimmed direct signal, before fades, gain, pan and room treatment. The target is above zero and at most full scale, and the signal can't be silent.

- Ducking anticipates speech by the full 120 ms when the chapter has that much audio before it. Without a ducking amount, the layer keeps its level.

- Normalize a loop from its trimmed source and treat the whole looped span as one signal. Reflections keep their ordinary decay after the loop ends.

- Speech is active at −50 dBFS RMS or above in either dry dialogue channel, after boundary fades. Ducking ramps linearly in amplitude, uses the stronger attenuation where ramps meet and can only lower the layer.

- Every stem covers the whole chapter clock. An empty group produces a silent stem.

- Every sum of stems, including the unscored mix and the master, must fit the signed PCM16 range. Otherwise refuse the mix.

- Stems and committed layered mixes use the same grouped PCM16 encoding, so the stems add up exactly to the master.

- Placement trims count inward from the ends of the dry sound, before any treatment.

- A mix preview reports amplitudes above absolute full scale through `ReadMix`. A read with a clipping callback reports signed PCM16 saturation, including positive 32768. Reads and writes without a report refuse saturation.

- Stem group names must be nonempty and unique. The base and unscored selections reference named groups, and each group can appear at most once in the unscored selection.

## Notes

Copy from `mix.go`, `dialogue_mix.go` and `stems.go` in `packages/cue/internal/media`.

The offline fail-first command `CGO_ENABLED=0 go test ./packages/mix/evals -run '^Test_MIX_02[0-7]_' -count=1 -v` compiled and ran 13 public evals with provider keys unset. Every added ID failed against the disposable stubs in `packages/mix/internal/playback/mix.go`. The implementation can replace those stubs and integrate sample reading and writing in the existing disposable playback package.

The MIX-027 audit correction compares peak Go heap across three layouts with the same 200 sounds and one active placed sound at a time. One comparison adds trailing silence with the placements fixed. The other widens the gaps at the same one-hour duration. Each comparison allows 16 MiB of heap growth for garbage-collection variation, and both one-hour cases retain the 128 MiB limit. The focused offline fail-first run `CGO_ENABLED=0 go test ./packages/mix/evals -run '^Test_MIX_027_' -count=1 -v` reached the `Mix` stub and failed in all three layouts.

After implementation, `CGO_ENABLED=0 go test ./packages/mix/evals -run '^Test_MIX_02[0-7]_' -count=1 -v` passed with both provider keys unset, including all three sparse placement layouts.

## Provenance

- evals 2027-01-01T01:11:47.359123063Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=161 failing=16 passing=145
- audit 2027-01-01T01:12:14.583721196Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T01:14:36.722001077Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=164 failing=19 passing=145
- audit 2027-01-01T01:14:56.174056053Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T01:21:33.890431882Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=166 failing=0 passing=166

## Audit

No findings; checked MIX-020, MIX-021, MIX-022, MIX-023, MIX-024, MIX-025, MIX-026, MIX-027
