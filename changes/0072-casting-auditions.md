---
module: cue
---

## Motivation

A 1.46 second audition in The Double Shadow was too short to make a reference.

## Interface

cue cast SCENE CUE DIRECTION, cue cast-reference JOB --voice ID --permit-generation, cue reference, production.audition(voice, line), project.take(id) and voice.set_reference(take, purpose=...). Use a verified audition imported with its exact receipt for offline evals. Use cue import audition FILE --quote ID --receipt FILE. No scene selection changes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### new:casting-auditions-casting
Cue MUST quote a single dry original voice reading one dialogue line, glossary applied, without requiring an existing generation sample. Keep unrelated scene sounds, provider voice IDs and prior audio out. Warn before purchase for short or risky durations, suggest a varied 6–20 word line, reject empty or over-25-word auditions. Use the same requests in hosted and command workflows. Produce distinct quote identities for different directions.

### new:casting-auditions-conversion
Cue MUST convert a successful authorized audition to a whole immutable WAV with the selected voice, original digest and provenance, validating actual duration of 2–30 seconds. Never pad by repeating the source. Reject wrong job type, stale bytes and unauthorized replacement. Staged reference assignments require the same independent attachment permission on apply. Allow a separate listening-only comparison without generation permission.

## Modified

## Removed

## Decisions
