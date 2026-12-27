---
module: cue
---

## Motivation

A director can attach a verified MP3 audition as a listening reference from the command line, yet applying the same assignment from a script reports STALE_AUDIO_SOURCE even when nothing changed. Encoder trim metadata must survive a catalog round trip without invalidating the take.

## Interface

Keep Voice.set_reference and the existing permission rules. Commit rechecks the retained take by value, including the presence and values of both trim fields.

## Added

### new:trimmed-auditions
A script MUST be able to apply a listening reference and, with explicit generation permission and an eligible duration, a generation reference from an unchanged verified MP3 audition with encoder trim. Preserve the original digest and the trimmed audio. Missing generation permission MUST still give GENERATION_PERMISSION_REQUIRED and changed original bytes MUST still give STALE_AUDIO_SOURCE, leaving prior references intact.

## Modified

## Removed

## Decisions

## Notes

Use the offline casting helpers and encoded eval fixtures. A test can extend the synthetic signal with complete audio frames to reach an eligible duration. Avoid external encoders or services. Check the comparison of the staged Take with the one read from the catalog on apply.
