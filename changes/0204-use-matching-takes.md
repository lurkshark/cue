---
module: cue
---

## Motivation

A recurring bell was recorded for the first scene. For the identical bell in the second scene, the plan says `reuse` and the order returns the first take for free. The director still needs to get it into the second scene. Direct selection rejects it, and copying the audio as an import loses the connection to the verified request. The design's recording workflow calls for previously verified matching recordings to remain reusable.

## Interface

Add `scene.reuse_take(job, take, id)` to `cue run`. It returns a take for this scene and job under a new local ID. Use the destination script for its `take.script` and the original verified request for `take.request`. Keep the source take, its selection and its spending history intact. Ordinary `select_take` and file imports keep their existing rules.

For an unfilled job with a verified match, `cue next` can offer the reuse script with the take reference already supplied. Applying still requires review under the project's policy.

## Added

### new:reuse-matched-take
`scene.reuse_take` MUST stage a local take with the original audio and verified request when that request matches the destination job. Reuse makes no provider call, order, hold or charge.

### new:reuse-selection
Applying reuse MUST select the first take for an empty job and leave an existing selection alone. The source scene and the new scene keep independent selections, edits and approvals.

### new:check-reuse-inputs
Reuse MUST reject a missing or damaged source, an unverified recording or a mismatched request, name the take and job and leave the destination unchanged. A change to the destination request after preview makes the saved change stale. A missing or damaged recording at apply time gives `STALE_AUDIO_SOURCE`.

### new:guide-matched-take
For a missing selection with a verified reusable recording, `cue next` MUST offer a working script to use the matching take before requesting an external file. A pending request alone never counts as a recording.

## Modified

## Removed

## Decisions

## Notes

Reproduced at `395386e` with an offline transport and two layered scenes. Give scene 07 an effect named `bell` and scene 08 one named `echo`, both described as “A copper bell with a clear ring” for 400 ms. Record only the first effect and give the second scene a local performance.

The second job reports `reuse`, `matched` and the first take. `cue next scene:08` asks for a WAV or MP3. Passing the returned take to `select_take("echo", take)` fails with `INVALID_RECORDING_JOB`. Using `add_take("echo", take.audio, id="reused")` makes a playable import whose `request` is `None`.

Follow the proposed script through apply and a fresh process. Compare the retained bytes and request with the source, check scene 08, then switch one selection without affecting the other. Include a changed description, an unrelated imported take and a source damaged after preview. Reject any provider traffic during reuse.
