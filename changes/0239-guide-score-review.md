---
bases:
    CUE-638: b483a80d
module: cue
---

## Motivation

With one theme in several scenes the agent needs to know whether to find a file, choose a take, review an old brief or fix just one entrance.

## Interface

Expose `piece:ID` in `cue next`, status, approvals and check diagnostics. Use the ordinary decision API with the piece as target. An approval covers the selected recording and the current brief and generation length. Read only the current project and report one executable next action. A shared selection can resolve many missing recordings but never places a cue by itself.

## Added

### new:score-readiness
Active linked uses MUST count a missing or damaged piece once with all affected locations. Identify unselected candidates separately from missing recordings. Report each unplaced required cue independently. Do not require unused library material or retired uses.

### new:score-review
A revised brief or target duration MUST flag the selected piece for review across its active uses and keep it playable. Selecting a matching take or approving the retained one for the current brief resolves the difference. A placement edit changes only the applicable mix review. Withhold affected approvals and surface unfinished work in check, status and guidance.

### new:score-guidance
For a required piece `cue next` MUST distinguish import, audition and explicit selection, approval of a retained take, placement and repair of invalid timing. Offer a working script with placeholders. Never propose repurchasing audio that only needs selection or placement. Respect the existing priority for unsettled charges and issues.

## Modified

### CUE-638
`cue next REF` MUST limit its answer to that scene, piece, issue, voice, order or change and the dependencies needed there. Include a shared score dependency for an affected scene. Retired scenes are skipped but their unsettled charges remain visible.

## Removed

## Decisions

## Notes

Complete the imported-theme milestone in two processes. Confirm that the same missing theme is counted once but two unplaced cues are individually actionable. Exercise an approved older take after another brief edit. Leave generation unadvertised until supported.
