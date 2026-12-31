---
module: cue
---

## Motivation

Cue can't know what an agent heard. An agent that has heard a page says so, and Cue keeps track of what is left.

## Interface

- `cue attest heard ID --note TEXT` records that the agent heard all of that audio.
- `cue attest heard REPORT --withdraw --reason TEXT` takes a report back.
- `project.status()` and `scene.listening` give coverage. `project.reports` lists the reports.

## Added

### new:was-cue-035
Only `cue attest heard` MUST add a heard report. It stores the exact recording, range, stage and note, and labels them as reported by the agent. Playing, rendering or fetching audio never adds one. A blank note fails.

### new:was-cue-036
Coverage MUST be the union of the heard ranges, so an overlap counts once. It tells unknown, partial and complete apart and gives the first range not heard. It belongs to one recording and stage, and never carries over to different audio.

### new:was-cue-315
Withdrawing a report MUST remove only that report from coverage. A range that another report covers still counts. The report stays in the history with its reason, and the same range can be reported again.

### new:was-cue-318
An unknown report MUST fail with `OBSERVATION_NOT_FOUND` and a blank reason with `REASON_REQUIRED`. Withdrawing twice returns the first reason. Neither a report nor its withdrawal changes a decision, an issue or the project's content.

## Modified

## Removed

## Decisions

- Listening reports, approvals, spending and pronunciation exceptions don't change the project's content revision.

- Listening coverage of a recording is unknown without a report, and otherwise partial or complete. Measure it in frames of the recording that was heard.

- A listening report can be withdrawn even if its audio is missing or altered, because withdrawing removes a claim and doesn't make one.

- Accept a listening report for a whole take. Cue can't tell what the listener heard, and a short take is often heard in one go.

## Notes
