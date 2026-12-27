---
module: cue
set:
    depends_on:
        - audio
---

## Motivation

Dialogue must sound like the recording the director chose. Cue converts 24 kHz and 44.1 kHz recordings to 48 kHz with straight lines between samples. An 8 kHz tone in a 24 kHz recording loses 2.5 dB and gains a false tone at 16 kHz only 12 dB below its original level. The compact 16 kHz clips an agent listens to have the opposite problem: a 10 kHz tone is heard as a 6 kHz tone, so the agent can report a defect that isn't in the recording.

## Interface

Commands and result fields stay the same. Audio made from sources at other rates gets new digests.

## Added

### new:clean-working-audio
Playback, mixes and renders of a source at another rate MUST keep tones up to 90% of half the lower rate within 0.5 dB, and MUST keep false tones at least 70 dB below a tone recorded at half of full scale.

### new:clean-compact-audio
In compact 16 kHz playback, a tone at 9 kHz or higher in the source MUST be at least 70 dB below its original level.

### new:conversion-peaks
When conversion pushes a loud sample past the PCM16 range, Cue MUST use the nearest value in range. The sample never wraps to the opposite sign.

## Modified

## Removed

## Decisions

## Notes

Needs the change that adds sample-rate conversion to the `audio` module, and the one that corrects the CUE-047, CUE-050 and CUE-067 evals. A scratch copy with this conversion passed every other existing eval.

Use one conversion for all callers: working audio, compact playback, `render --lines`, sound search and voice references. Frame counts, excerpt positions and the rule that a clip equals the same part of the full render don't change.

Raise `programDryRendererVersion` so cached chapters aren't reused. Projects made before this change don't need to keep working, so a cold check of an older delivery may report `COLD_MISMATCH`.

Convert mono once and copy it to both channels. `set_layers` on a five-minute scene took 11.8 s when each channel was converted separately with a function call per sample, against a 5-second script limit.
