---
module: cue
---

## Motivation

A generation reference is a recording of someone's voice that leaves the machine. Using it needs permission that a script can't give itself.

## Interface

- `voice.add_sample(audio, label=)`, `voice.samples`.
- `voice.set_reference(audio_or_take)` for generation, `voice.clear_reference(reason)`, `voice.generation_ref`.
- `cue apply CHANGE --permit-generation VOICE --reason TEXT`, once for each voice.

## Added

### new:was-cue-031
A voice MUST accept any number of listening samples in order. They never enter a request and never change one.

### new:was-cue-032
A change that sets a generation reference MUST list the voice in `needs`. Applying it without `--permit-generation` for that voice fails with `GENERATION_PERMISSION_REQUIRED`. The permission covers exactly that recording and is kept with the reason.

### new:was-cue-033
Clearing a reference MUST withdraw the permission at once and keep the recording for listening. Setting the same recording again needs a new permission. An earlier change can't bring an old permission back.

### new:was-cue-180
A generation reference MUST be 2 to 30 seconds of sound that isn't silent, taken whole from its source, which can be an MP3. Shorter audio is never repeated to fill it. The original file and its digest are kept, and a source that has changed fails.

### new:was-cue-040
`review.voice` MUST put the voice's listening samples first and then its selected performances, in scene order. Comparing never gives permission to send a sample to a provider.

### new:reference-digest
`voice.generation_ref.digest` MUST be the digest of the audio as it is sent to a provider. The original file is kept with its own digest.

## Modified

## Removed

## Decisions

- Permission to send a voice clip to a provider can be withdrawn. History keeps the withdrawal and its reason, and using the clip again needs new permission.

- A request that uses a voice clip needs current permission for it and an intact, nonsilent file that matches its recorded digest.

- Using a voice clip for generation needs explicit permission for that voice and that exact take. A listening-only clip needs no permission.

## Notes
