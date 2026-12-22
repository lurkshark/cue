---
module: cue
---

## Motivation

The keeper in Tomorrow’s Weather needed a narrator without an invented character.

## Interface

cue import voice FILE --id ID [--base REV], cue show voice:ID, cue status. JSON card with name, direction and optional character, fish_id.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### new:voice-cards-speaker
Creating a voice MUST accept a narrator with just name and direction and retain optional character notes and provider voice ID independently. Expose stable ID and card revision and list summaries separately from dialogue.

### new:voice-cards-revise
Updating a card MUST require the current content revision, retain its stable identity and unrelated cards, and change revision only on semantic differences. Reject missing or stale bases, empty direction and unknown fields without changing stored data.

## Modified

## Removed

## Decisions
