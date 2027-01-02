---
module: cue
---

## Motivation

A writer should be able to put a radio in a room without inviting the model to compose an underscore or silencing a spoken reference to a song.

## Interface

Add `diegetic=True` on effects and ambience with a trailing `diegetic` token inside the bracketed screenplay header. Expose the flag on the cue. An omitted flag is false. Pass it to the owning job's direction. A score remains a music cue.

## Added

### new:round-trip-radio
Scene and project script writing, replacement and export MUST preserve the flag, description, ID, duration and start. Reject the flag on dialogue, pauses and music with the cue or source line. An unchanged round trip stages nothing.

### new:radio-ownership
Only an explicitly flagged effect or ambience MUST permit in-world music in its owning request. Preserve spoken references to music. With score disabled the radio remains valid. Guide a director to an independent route or import if embedding is unsupported. Classify the resulting audio with its effect or ambience.

## Modified

## Removed

## Decisions

## Notes

Inspect compiled prompts for unflagged and flagged versions. Change just the flag on a separate radio, then on an embedded one. Check that the other requests are stable and the scene's music stem stays silent.
