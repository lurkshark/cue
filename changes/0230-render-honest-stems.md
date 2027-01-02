---
bases:
    CUE-505: 5638eb5b
    CUE-683: b4680a93
module: cue
---

## Motivation

The editor needs a music-free mix for review even when the actors and effects came in one file. A stem labeled dialogue would misrepresent that file.

## Interface

Use `cue render scene:ID --stems` on every scene. Report the base name and contents in the result. Allow `stem=` on fixed scene sounds with effects as default, ambience or music as alternatives. Linked recordings use their own category. Keep program placements and mastering downstream.

## Added

### new:base-stem
For isolated dialogue the base stem MUST be `dialogue`. For mixed or unknown audio return `performance` instead, identifying recorded contents. Independent effects and ambience contribute only to their own stems. In-world music remains with its owner. Empty groups are silent.

### new:stem-parity
Ordinary and stem renders MUST produce identical master samples with or without a cached mix, including fractional levels, overlapping tails, suppression and gaps. Apply grouping and PCM16 rounding consistently to playback ranges and rendered samples. Checks report overload in any stem, unscored sum or master. Refuse both renders with `MIX_OVERLOAD` even if another group cancels it.

## Modified

### CUE-683
When a scene's mix, one of its stems or the program exceeds full scale, `cue next` MUST lead to lowering it, with the position and the reduction that would fit, before any task that listens to, renders or approves that audio. For a stem, name the stem.

### CUE-505
Every scene MUST support `cue render scene:ID --stems`. At each frame the base, separate effects and separate ambience add exactly to `unscored`. Adding `music` gives `master`. Include all groups at the same length through the last tail, even with no placements.

## Removed

## Decisions

## Notes

Exercise cold and cached manifests, ordinary first and stems first. Compare fresh and saved WAV samples, group overloads, zero placements and delivery export. Use MIX-020 through MIX-027, including grouped PCM16 addition, without requiring isolated stems from a composite recording. Include a stem overload that another group cancels in the master and check that `cue next` leads to lowering it before suggesting a render.
