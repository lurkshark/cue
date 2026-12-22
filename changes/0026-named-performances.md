---
module: cue
---

## Motivation

The Tower director had to save a script by hand and build a comparison from long paths.

## Interface

cue takes SCENE [--keep NAME REF --reason TEXT | --compare REF:START_MS:END_MS ...] with page or export. current refers to the selected raw performance.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### new:named-performances-names
List verified earlier and matching performances separately from auditions and sound jobs with stable short refs, provenance, availability and names. Keep MUST pin the recording, reason and matching script if available. Same name and content is idempotent. Reject conflicting reuse. Missing or corrupt sources MUST remain unavailable.

### new:named-performances-readings
Compare MUST accept independent times for each short ref or name, use the shared listening bridge, retain labels and support replay of a single name across processes. No implicit selection, approval or overwriting. Reject unknown or ambiguous references.

## Modified

## Removed

## Decisions
