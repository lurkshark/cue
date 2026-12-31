---
module: cue
---

## Motivation

A recording that was paid for should be found again whenever the same request comes up, and never be bought twice. That can only be shown once an order can be sent, so this follows `cue submit`. Auditions follow the same path. A voice is chosen by hearing it speak a line, and that recording belongs to the voice and to no scene.

## Interface

- `production.plan`, `production.compile` and `production.order` use the actions `reuse` and `pending`.
- `scene.selected_takes`, `take.request` and `take.request.voice_refs`.
- `production.order(requests, replace_damaged=True)`.

- `production.audition(voice, line_or_text, direction=)` returns a request for one line without a reference.
- `production.test_line(voice, line, term=)` returns a request with the voice's current reference, for the whole line or a phrase around a term.
- `voice.auditions` lists what was ordered, with its text, state and take.

## Added

### new:was-cue-171
A recording MUST match a request only if its receipt and its bytes both check out. Each job is reported as recorded, missing, out of date or damaged. An imported take is playable, and its match is unknown.

### new:was-cue-172
Going back to an earlier text or direction MUST find the recording that was made from it. Changing a listening sample or an edit leaves every match alone. Changing a generation reference lists exactly the scenes in which that voice speaks.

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

### new:reuse-and-pending
A job with a matching recording MUST be `reuse`, and one with an unsettled request `pending`. Neither adds to an estimate or is sent again, also when it comes from another scene and also when something would block a new request.

### new:reference-audit
`scene.selected_takes` MUST list the selected take of each job. `take.request` is the request a recording was made from, or `None` for an imported take. Its `voice_refs` maps each voice to the digest of the reference that was sent.

### new:damaged-paid-recording
A job whose paid recording is damaged or missing MUST be `blocked` and name the file to put back, and never be `record`. Only an order with `replace_damaged=True` buys it again, once, and `cue submit` lets that order through.

### new:retake-orders
While an issue's `regenerate` choice is open, a part that records that performance again MUST be sent only if the grant was given under that choice, the request differs from the earlier recording's, and no other retake for that choice is open or delivered. Under the delegated and consultative policies the choice MUST be the producer's. A choice that changed after the grant stops only that part.

## Modified

## Removed

## Decisions

- When several intact recordings match, prefer the selected take and then the earliest one.

- A pronunciation test has at most 25 spoken words, is always optional and leaves the script's canonical line unchanged.

- Suggest a pronunciation check for a term only when at least two voices speak it across active scenes.

- An audition for a role belongs to the voice. Never store it as a hidden scene, because scenes count toward the forecast, readiness and the program.

## Notes
