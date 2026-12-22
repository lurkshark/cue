---
module: cue
---

## Motivation

Night Shift needed an indoor chime to sound like the same chime heard from the stairwell.

## Interface

cue treat FILE SETTINGS.json --out NEW.wav; audio.treat(**settings). Shared gain_db, pan and acoustics settings.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:room-treatment-filters
Apply fades and linear gain first, then optional highpass_hz and lowpass_hz on both channels. Verify measurable rejection of below-band and above-band tones and preservation of in-band content. Bypass MUST preserve the dry signal. Reject nonfinite, inverted and out-of-band settings before output.

### new:room-treatment-space
Scale stereo difference with width from 0 to 2, preserving the midpoint. Pan from -1 left to 1 right attenuates the opposite channel. Optional acoustics.end_pan MUST sweep linearly over the direct signal. Report invalid ranges and preserve the input.

### new:room-treatment-reflections
Apply up to twelve nonrecursive returns from filtered mono before direct panning, with independent pan, negative gain, optional low-pass and 1–500 ms delay. Preserve direct onset and include the final tail. A single impulse MUST produce returns at the exact frames. Hosted and file versions MUST agree.

## Modified

## Removed

## Decisions
