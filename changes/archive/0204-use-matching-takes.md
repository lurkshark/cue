---
module: cue
phase: applied
run: 20270101T234524-7b4a69a1c409aa897fafb933
---

## Motivation

A recurring bell was recorded for the first scene. For the identical bell in the second scene, the plan says `reuse` and the order returns the first take for free. The director still needs to get it into the second scene. Direct selection rejects it, and copying the audio as an import loses the connection to the verified request. The design's recording workflow calls for previously verified matching recordings to remain reusable.

## Interface

Add `scene.reuse_take(job, take, id)` to `cue run`. It returns a take for this scene and job under a new local ID. Use the destination script for its `take.script` and the original verified request for `take.request`. Keep the source take, its selection and its spending history intact. Ordinary `select_take` and file imports keep their existing rules.

For an unfilled job with a verified match, `cue next` can offer the reuse script with the take reference already supplied. Applying still requires review under the project's policy.

## Added

### CUE-665
`scene.reuse_take` MUST stage a local take with the original audio and verified request when that request matches the destination job. Reuse makes no provider call, order, hold or charge.

### CUE-666
Applying reuse MUST select the first take for an empty job and leave an existing selection alone. The source scene and the new scene keep independent selections, edits and approvals.

### CUE-667
Reuse MUST reject a missing or damaged source, an unverified recording or a mismatched request, name the take and job and leave the destination unchanged. A change to the destination request after preview makes the saved change stale. A missing or damaged recording at apply time gives `STALE_AUDIO_SOURCE`.

### CUE-668
For a missing selection with a verified reusable recording, `cue next` MUST offer a working script to use the matching take before requesting an external file. A pending request alone never counts as a recording.

## Modified

## Removed

## Decisions

- The `take` argument accepts either a take object or its retained reference. Guidance supplies the reference and prompts for a new local ID.
- The local take reports `reused` as its origin.

## Notes

Reproduced at `395386e` with an offline transport and two layered scenes. Give scene 07 an effect named `bell` and scene 08 one named `echo`, both described as “A copper bell with a clear ring” for 400 ms. Record only the first effect and give the second scene a local performance.

The second job reports `reuse`, `matched` and the first take. `cue next scene:08` asks for a WAV or MP3. Passing the returned take to `select_take("echo", take)` fails with `INVALID_RECORDING_JOB`. Using `add_take("echo", take.audio, id="reused")` makes a playable import whose `request` is `None`.

Follow the proposed script through apply and a fresh process. Compare the retained bytes and request with the source, check scene 08, then switch one selection without affecting the other. Include a changed description, an unrelated imported take and a source damaged after preview. Reject any provider traffic during reuse.

The focused offline eval run used `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_66[5-8]_'` with provider keys unset. CUE-665 through CUE-667 reached the missing `scene.reuse_take` operation. CUE-668 reached the fallback file import despite a verified match. Its pending-request case passed.

The script operation can be added in `internal/scripthost/recordings.go`. The recording, receipt and saved change code under `internal/project` can stage and apply the local take. The recording guidance lives in `internal/project/work_guidance.go`.

Fireweed quick verification passed. A focused offline rerun passed CUE-665 through CUE-668 after guidance was refined to check all unfilled jobs in the scene.

## Provenance

- evals 2027-01-01T23:52:29.44721218Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1206 failing=9 passing=1197
- audit 2027-01-01T23:53:20.015635821Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T00:02:24.256587905Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1206 failing=0 passing=1206

## Audit

No findings; checked CUE-665, CUE-666, CUE-667, CUE-668
