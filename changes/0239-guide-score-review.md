---
bases:
    CUE-515: c779e329
    CUE-518: 19a0e795
    CUE-519: de46c6db
    CUE-561: 2e5f1520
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
A revised brief or target duration MUST flag the selected piece for review across its active uses and keep it playable. Selecting a matching take or approving the retained one for the current brief resolves the difference. A placement edit changes only the applicable mix review. Withhold affected approvals and surface unfinished work in check, status and guidance. Changing provider alone never invalidates the recorded brief.

### new:score-guidance
For a required piece `cue next` MUST distinguish import, audition and explicit selection, approval of a retained take, placement and repair of invalid timing. Offer a working script with placeholders. Never propose repurchasing audio that only needs selection or placement. Respect the existing priority for unsettled charges and issues.

### new:piece-approval
A piece approval MUST cover its selected take, brief and requested length. Recheck it on scene approval for linked cues and on publication for active program uses, including program-only music. Identify missing approvals. A shared edit or placement change reopens affected mix review without changing the recording approval. Unlinked fixed audio and unused library pieces create no piece approval requirement.

## Modified

### CUE-515
The producer's choice MUST be either `choose` on that change or `revise` on the scene, script, voice or piece in question. A `revise` covers later edits to its target until one of them is applied. An agent's decision never counts.

### CUE-518
Under delegated and autonomous policies, agent approvals MUST count for voices, scripts, takes, pieces and scenes, except on the version the producer last asked to `revise`. Approving that version fails with `APPROVAL_BLOCKED`. Under consultative policy only producer approvals count and the agent can record just `note` and `revise`. Delivery decisions always belong to the producer.

### CUE-519
`scene.stale` MUST be true exactly when an earlier approval of the scene, its script, its takes, its linked pieces or its voices no longer covers the current version.

### CUE-561
`project.publish` MUST accept only an intact stored render of the current revision and record its settings and digest. List and block on open issues in active scenes, missing current scene approvals and missing current approvals of directly placed program pieces. Publishing the same render again stages nothing.

### CUE-638
`cue next REF` MUST limit its answer to that scene, piece, issue, voice, order or change and the dependencies needed there. Include a shared score dependency for an affected scene. Retired scenes are skipped but their unsettled charges remain visible.

## Removed

## Decisions

## Notes

Complete the imported-theme milestone in two processes. Confirm that the same missing theme is counted once but two unplaced cues are individually actionable. Exercise an approved older take after another brief edit. Check an unapproved program-only piece at publication, a producer revision and a stale preview after an intervening decision. Leave generation unadvertised until supported.
