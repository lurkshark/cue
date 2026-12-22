---
module: cue
---

## Motivation

A later pronunciation correction should supersede an earlier exception without hiding it.

## Interface

cue verify ISSUE VERSION pass|fail REF START_MS END_MS --evidence TEXT; cue issues ID; cue history issue:ID. Exercise acceptance first and test unavailable results as failures. Later changes exercise committed edits and replacements.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### new:verified-outcome-verify
Cue MUST require a selected remedy, current issue version, nonempty evidence and valid window on the applicable current audio. Acceptance rechecks the cited original. A replacement must identify a new recording. A repair must identify the committed result. Block verification of unavailable results. Reject stale, unrelated or preview-only evidence.

### new:verified-outcome-outcome
Pass MUST record result identity, exact range, actor and outcome and close the issue. Fail MUST retain evidence and reopen a choice. A new issue may explicitly supersede a resolved one. Show only current outcomes in the handoff and all events in history. No action here grants approval.

## Modified

## Removed

## Decisions
