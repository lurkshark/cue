---
module: cue
---

## Motivation

A voice is chosen by hearing it speak a line. That request is separate from any scene, and its audio can become a reference.

## Interface

- `production.audition(voice, line_or_text, direction=)` returns a request for one line without a reference.
- `production.test_line(voice, line, term=)` returns a request with the voice's current reference, for the whole line or a phrase around a term.
- `voice.auditions` lists what was ordered, with its text, state and take.

## Added

### new:was-cue-179
An audition MUST contain one spoken line with its direction and readings, and no reference, scene sound or other voice. It works for a voice without any scene. An empty line or one over 25 words fails, and fewer than 6 words gives a warning.

### new:was-cue-181
A line test MUST use the voice's permitted reference. With `term`, it takes a phrase around that use, also from a line that is too long.

### new:was-cue-182
`production.plan` MUST list terms that several voices speak, with the recordings that already contain them, and suggest a test only for voices without one. Tests are never part of the total.

### new:was-cue-332
`voice.auditions` MUST list every audition of that voice, oldest first, with the exact text and direction sent, its state and its take. Later changes to the voice or the glossary don't alter the list.

### new:was-cue-333
An audition MUST NOT change a scene, readiness or the program. Its hold and charge count in the budget.

## Modified

## Removed

## Decisions

- A pronunciation test has at most 25 spoken words, is always optional and leaves the script's canonical line unchanged.

- Suggest a pronunciation check for a term only when at least two voices speak it across active scenes.

- An audition for a role belongs to the voice. Never store it as a hidden scene, because scenes count toward the forecast, readiness and the program.

## Notes
