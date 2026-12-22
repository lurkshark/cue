---
module: cue
---

## Motivation

Room Tone required lowering a noisy patch without attenuating a replacement placed over it.

## Interface

scene.set_envelopes(master_sha256, intervals), cue mix-check SCENE. Each interval uses start_ms, end_ms, exactly one of mute or gain_db and optional fade_in_ms and fade_out_ms.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:gain-automation-automation
Apply envelope gain to the finished dry scene before new placements. Ramp linearly in amplitude from unity to target and back within each interval. Mute reaches exact zero. Outside frames and overlaid sounds MUST be unchanged. Support gain from -96 to +24 dB.

### new:gain-automation-pins
Reject overlapping or out-of-bounds intervals, incompatible targets and fades longer than the interval. A changed dry digest MUST invalidate affected timings until rechecked. A local replace_ms placement may suppress the original only for a validated span fitting both signals. Guidance MUST warn about dialogue under the patch. Muting a disputed interval or replacing it requires current edit authority before persistence.

## Modified

## Removed

## Decisions
