---
module: mix
---

## Motivation

A finished scene is dialogue with sounds placed on it, ambience that loops and drops under speech, and separate tracks for delivery. Today a long scene with two distant sounds can fail for lack of memory, and stems need a second route through the code.

## Interface

`Mix` takes a base value and an ordered list of placed sounds and returns a value. Each sound has a start frame, a level, and optional looping up to an end frame, ducking under given intervals and suppression of the base. `Stems` returns one value for each named group and for the whole.

## Added

### new:exact-starts
A placed sound MUST start at its exact frame, including before other sounds end, and sounds that overlap add up. The result is long enough for the last tail.

### new:sound-alone
Changing one placed sound MUST change only the frames where the old or the new sound is audible.

### new:replace-base
A sound MAY suppress the base for an interval. Exactly that interval of the base MUST be silent, with everything else in the base unchanged.

### new:loops
A looping sound MUST repeat with equal-power overlaps and end exactly at the requested frame. A loop needs at least three overlap lengths of material, or it fails.

### new:ducking
Ducking MUST lower only its own sound, by the given level, during the given intervals. Breaks shorter than 500 ms are joined. The level starts to fall up to 120 ms before speech and returns over 400 ms.

### new:stems-add-up
Stems MUST all have the same length, and their sum MUST equal the whole mix exactly, sample by sample, when nothing is clipped.

### new:overloads
Reading a mix MUST report where its samples exceed full scale and by how much, and never clip or lower the level silently.

### new:long-mixes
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

## Notes

Copy from `mix.go`, `dialogue_mix.go` and `stems.go` in `packages/cue/internal/media`.
