---
module: cue
---

## Motivation

A delivery is a finished render that the producer can accept. Publishing it, accepting it and exporting it are separate acts.

## Interface

- `project.publish(render)` stages a delivery, `delivery:ID`. `project.deliveries` lists them.
- `cue attest decision delivery:ID approve|revise --reason TEXT`.
- `cue export REF PATH` writes a copy to a new path. `REF` is `render:ID`, `scene:ID`, `take:ID`, `sound:ID`, `delivery:ID`, `brief`, `script:SCENE`, `voice:ID` or `transcript:TAKE`. For a render, `--scene ID` or `--stem NAME` selects a part. `scene:ID` is the scene's own mix. `cue listen delivery:ID` plays a delivery.

## Added

### new:was-cue-016
`cue export` MUST write a new file and return its path, format, digest and the project's revision. The brief comes out in the form that `project.brief.replace` accepts, a script in the form of `scene.set_script`, and a voice or a transcript as JSON. An existing path or one inside `.cue` fails, and no partial file is left.

### new:was-cue-140
`project.publish` MUST accept only a stored, intact render of the current revision, and record its settings and digest. It fails while an issue in an active scene is open or a scene lacks a current approval, and lists them. Publishing the same render again stages nothing.

### new:was-cue-142
A producer's decision about a delivery MUST be tied to that exact audio. It approves no scene, take or voice, and theirs don't approve it. A later program is a new delivery without a decision.

### new:was-cue-211
`project.delivery_report(delivery)` MUST list each scene with its take and digest, open issues, ranges not heard and approvals. It is the same after a restart and changes nothing.

### new:was-cue-212
The report MUST tell apart a damaged file, a missing scene, an old selection and a stale approval, and name each target. Intact audio is never described as approved.

### new:was-cue-297
Exporting a take MUST write its exact original bytes, for any take the project has. If the stored file is missing or altered, it fails with `STALE_AUDIO_SOURCE` and writes nothing.

### new:stale-export
Exported text of the brief or a script MUST name the revision it came from. Passing it back fails with `STALE_EXPORT` if that object has changed since. Text without a revision is accepted. The revision line is never part of the stored text.

## Modified

## Removed

## Decisions

- Publishing equal settings for the same revision reuses the existing delivery. Deliveries with different peak ceilings stay distinct even when their bytes match.

- An unresolved issue in an active scene or a missing current scene approval blocks publication.

## Notes

The producer can hear and judge a render before it is published, with `cue listen render:ID` or an exported file. Passages that nobody has heard are listed in the impact and don't block publishing.
