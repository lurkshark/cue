---
module: cue
---

## Motivation

A director should resume a partially answered interview without repeating settled choices.

## Interface

cue answer KEY VALUE ... [--reason TEXT]; cue setup --preview; cue setup; cue show brief. Use title, audience, treatment, narrator, sound, strategy, editorial_policy. Use integrated-scene@1 and layered-scene@1 as initial strategy values. Offer delegated by default without requiring an explicit answer.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### new:producer-interview-answers
answer MUST commit any valid subset atomically and return known fields and remaining questions. Reject unknown fields, duplicates and blank answers together. next MUST ask for the earliest missing required field, respect revisions of answers and offer integrated and layered strategy tradeoffs after creative intent.

### new:producer-interview-discretion
A missing editorial_policy MUST resolve to delegated. Offer consultative and autonomous explicitly. Changing mode, including after setup, requires a recorded producer choice and rationale via --reason TEXT. Reject invalid modes or missing rationale and show prior policy and current authority on reopen. A policy change preserves authored work.

### new:producer-interview-bible
Preview MUST expose a readable Markdown bible and missing answers without persisting it. With all fields except optional policy answered, setup MUST freeze the preview as a versioned brief and create exactly one addressable opening draft 01 tied to the first source. Refuse incomplete setup, preserve authored content on repeat, and direct next to adaptation.

## Modified

## Removed

## Decisions
