---
audit_rounds: 1
module: cue
phase: applied
run: 20270101T081317-b901751a6d0c9a903edc7894
---

## Motivation

A delivery is a finished render that the producer can accept. Publishing it, accepting it and exporting it are separate acts.

## Interface

- `project.publish(render)` stages a delivery, `delivery:ID`. `project.deliveries` lists them.
- `cue attest decision delivery:ID approve|revise --reason TEXT`.
- `cue export REF PATH` writes a copy to a new path. `REF` is `render:ID`, `scene:ID`, `take:ID`, `sound:ID`, `delivery:ID`, `brief`, `script:SCENE`, `voice:ID` or `transcript:TAKE`. For a render, `--scene ID` or `--stem NAME` selects a part. `scene:ID` is the scene's own mix. `cue listen delivery:ID` plays a delivery.

## Added

### CUE-560
`cue export` MUST write a new file and return its path, format, digest and the project's revision. The brief comes out in the form that `project.brief.replace` accepts, a script in the form of `scene.set_script`, and a voice or a transcript as JSON. An existing path or one inside `.cue` fails, and no partial file is left.

### CUE-561
`project.publish` MUST accept only a stored, intact render of the current revision, and record its settings and digest. It fails while an issue in an active scene is open or a scene lacks a current approval, and lists them. Publishing the same render again stages nothing.

### CUE-562
A producer's decision about a delivery MUST be tied to that exact audio. It approves no scene, take or voice, and theirs don't approve it. A later program is a new delivery without a decision.

### CUE-563
`project.delivery_report(delivery)` MUST list each scene with its take and digest, open issues, ranges not heard and approvals. It is the same after a restart and changes nothing.

### CUE-564
The report MUST tell apart a damaged file, a missing scene, an old selection and a stale approval, and name each target. Intact audio is never described as approved.

### CUE-565
Exporting a take MUST write its exact original bytes, for any take the project has. If the stored file is missing or altered, it fails with `STALE_AUDIO_SOURCE` and writes nothing.

### CUE-566
Exported text of the brief or a script MUST name the revision it came from. Passing it back fails with `STALE_EXPORT` if that object has changed since. Text without a revision is accepted. The revision line is never part of the stored text.

## Modified

## Removed

## Decisions

- Publishing equal settings for the same revision reuses the existing delivery. Deliveries with different peak ceilings stay distinct even when their bytes match.

- An unresolved issue in an active scene or a missing current scene approval blocks publication.

- A publication preview is applied separately from content edits so the published render still describes the committed revision when publication takes effect.

- Delivery listening coverage uses attested windows on the exact retained master or its exact chapter artifacts. Chapter ranges are relative to the start of each chapter.

## Notes

The producer can hear and judge a render before it is published, with `cue listen render:ID` or an exported file. Passages that nobody has heard are listed in the impact and don't block publishing.

The offline eval run `go test ./packages/cue/evals -run '^Test_CUE_(018|383|518|532|56[0-6])_' -count=1 -v` built successfully with `CGO_ENABLED=0` and provider keys unset. CUE-560, CUE-565 and CUE-566 failed because `cue export` is unavailable. CUE-561 through CUE-564 failed because `project.publish` is unavailable, which also prevents creating the delivery needed by the report and decision evals. The reachable CUE-018, CUE-383, CUE-518 and CUE-532 cases passed. The existing CUE-518 delivery decision and CUE-532 chapter export cases skipped until this change supplies their routes.

Fixture checks confirmed that the two peak ceilings yield the same master digest, the approval prerequisites can be satisfied, and hearing the first 90 ms of a 400 ms chapter leaves [90, 400) unheard. The current export and publication behavior can be added in the implementation-writable command, project and script host files under `packages/cue/internal/`.

The audit correction adds separate CUE-561 cases for an open issue on an approved scene and a missing scene approval with no issues. Both fixtures produced a fresh stored render and independently reached the expected unavailable `project.publish` operation. CUE-563 now requires the report to associate `opening-noise` with scene `07` and rejects an association with scene `08`. An offline fixture probe confirmed the open issue is filed under scene `07` and that the assertion accepts nested and explicitly scene-tagged findings while rejecting detached, misassigned, and closed findings.

With `CGO_ENABLED=0` and provider keys unset, `go test ./packages/cue/evals -run '^Test_CUE_(561|563)_' -count=1 -v` built and failed as expected at the unavailable publication operation, which also supplies the delivery prerequisite for the report.

The implementation passed all 19 top-level evals selected by `go test ./packages/cue/evals -run '^Test_CUE_(018|383|518|532|56[0-6])_' -count=1 -v` with `CGO_ENABLED=0` and both provider keys unset. This includes the producer-only delivery decision and the historical chapter export after a newer take was selected. A separate offline executable probe rejected a metadata-directory alias and a dangling destination symlink. Two simultaneous exports to one fresh path produced one complete file with the reported digest, one `EXPORT_EXISTS` error and no staging files.

## Provenance

- evals 2027-01-01T08:24:30.430197686Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=807 failing=20 passing=781
- audit 2027-01-01T08:25:14.022102138Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T08:31:55.161011313Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=810 failing=23 passing=781
- audit 2027-01-01T08:32:17.993229656Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T08:45:43.793833397Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=811 failing=0 passing=807

## Audit

No findings; checked CUE-560, CUE-561, CUE-562, CUE-563, CUE-564, CUE-565, CUE-566
