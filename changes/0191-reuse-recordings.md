---
module: cue
---

## Motivation

A recording that was paid for should be found again whenever the same request comes up, and never be bought twice. That can only be shown once an order can be sent, so this follows `cue submit`.

## Interface

- `production.plan`, `production.compile` and `production.order` use the actions `reuse` and `pending`.
- `scene.selected_takes`, `take.request` and `take.request.voice_refs`.
- `production.order(requests, replace_damaged=True)`.

## Added

### new:was-cue-171
A recording MUST match a request only if its receipt and its bytes both check out. Each job is reported as recorded, missing, out of date or damaged. An imported take is playable, and its match is unknown.

### new:was-cue-172
Going back to an earlier text or direction MUST find the recording that was made from it. Changing a listening sample or an edit leaves every match alone. Changing a generation reference lists exactly the scenes in which that voice speaks.

### new:reuse-and-pending
A job with a matching recording MUST be `reuse`, and one with an unsettled request `pending`. Neither adds to an estimate or is sent again, also when it comes from another scene and also when something would block a new request.

### new:reference-audit
`scene.selected_takes` MUST list the selected take of each job. `take.request` is the request a recording was made from, or `None` for an imported take. Its `voice_refs` maps each voice to the digest of the reference that was sent.

### new:damaged-paid-recording
A job whose paid recording is damaged or missing MUST be `blocked` and name the file to put back, and never be `record`. Only an order with `replace_damaged=True` buys it again.

## Modified

## Removed

## Decisions

- When several intact recordings match, prefer the selected take and then the earliest one.

## Notes
