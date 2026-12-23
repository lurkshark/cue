---
module: cue
---

## Motivation

The layered workflow needs continuous dialogue plus individually reusable effects and beds.

## Interface

Use plan, prompts, compile and production.compile with layered strategy. Supply a provider voice ID per speaker.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### new:drama-and-sound-drama
Cue MUST generate one fish-audio/drama-3 performance of ordered voice and directed text pairs, bracketed acting direction and pronunciation-aware readings. Preserve canonical punctuation and words when stripping allowed acting tags. Reject changed speech, invalid nested tags, ambiguous beat syntax and missing fish_id. Reject acting markup inside a multiword pronunciation and retain valid tags adjacent to the phrase. Surface the affected turn in glossary previews.

### new:drama-and-sound-sound-jobs
Generate one Seed job per sfx or ambience cue keyed by cue ID with decimal seconds and description via its own route. Omit pauses and score from purchases. A changed sound template, duration or route MUST invalidate exactly the affected jobs. Editing speech MUST leave unchanged sound jobs reusable.

## Modified

## Removed

## Decisions
