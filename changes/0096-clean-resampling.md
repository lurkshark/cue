---
module: cue
set:
    depends_on:
        - audio
---

## Motivation

Dialogue must sound like the recording the director chose. Cue converts 24 kHz and 44.1 kHz recordings to 48 kHz with straight lines between samples. An 8 kHz tone in a 24 kHz recording loses 2.5 dB and gains a false tone at 16 kHz only 12 dB below its original level. The compact 16 kHz clips an agent listens to have the opposite problem: a 10 kHz tone is heard as a 6 kHz tone, so the agent can report a defect that isn't in the recording.

## Interface

Commands and result fields stay the same. A cold check adds the status `renderer_changed` and the finding `RENDERER_CHANGED`. Audio made from sources at other rates gets new digests.

## Added

### new:clean-working-audio
Playback, mixes and renders of a source at another rate MUST keep tones up to 90% of half the lower rate within 0.5 dB, and MUST keep false tones at least 70 dB below a tone recorded at half of full scale.

### new:clean-compact-audio
In compact 16 kHz playback, a tone at 9 kHz or higher in the source MUST be at least 70 dB below its original level.

### new:conversion-peaks
When conversion pushes a loud sample past the PCM16 range, Cue MUST use the nearest value in range. The sample never wraps to the opposite sign.

### new:earlier-renderer
When a cold check can't reproduce a delivery that an earlier renderer made, and its inputs are unchanged, Cue MUST report `renderer_changed` and `RENDERER_CHANGED` with a hint to render again. `COLD_MISMATCH` remains for a difference the renderer doesn't explain. The saved master MUST still verify, play and export.

### new:earlier-edits
Edits, mixes and saved options made before this change MUST keep their saved audio and their approvals. Approvals of recordings and unedited scenes stay too. New renders and new edits use the new conversion.

## Modified

## Removed

## Decisions

## Notes

Needs the change that adds sample-rate conversion to the `audio` module, and the one that corrects the CUE-047, CUE-050 and CUE-067 evals. A scratch copy with this conversion passed every other existing eval.

Use one conversion for all callers: working audio, compact playback, `render --lines`, sound search and voice references. Frame counts, excerpt positions and the rule that a clip equals the same part of the full render don't change.

`programDryRendererVersion` must change so cached chapters aren't reused. Record the renderer version with each saved render, and treat a render without one as version 1. In a scratch copy, existing projects failed their cold check with `COLD_MISMATCH` because the saved render didn't say which conversion made it. Their committed edits and layered mixes kept the same audio, because Cue stores it.

Convert mono once and copy it to both channels. `set_layers` on a five-minute scene took 11.8 s when each channel was converted separately with a function call per sample, against a 5-second script limit.

For new:earlier-renderer, keep a small project made with the earlier code under `evals/`, containing a 24 kHz take, an edit and a rendered program.
