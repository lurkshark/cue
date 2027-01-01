---
bases:
    CUE-528: "82160963"
module: cue
---

## Motivation

A producer working under the consultative policy agrees to repair a 20 ms click. Cue then lets the same script cut the scene from 1,000 ms to 40 ms without asking again. The producer's choice has to mean the repair that was described to them.

## Interface

The choice of `edit` on an issue covers the passage the producer was told about, with a little room for fades. A change that alters more lists the producer's choice in `needs`, like any other edit of a recorded scene, and the issue's own repair can still go ahead in a change of its own.

The impact names the ranges outside the passage that need the choice.

## Added

## Modified

### CUE-528
A producer's choice on an issue MUST also cover the edit that carries it out, or for `regenerate`, selecting the new take and going back to the old one. An edit is covered where it changes audio within the issue's range or up to 250 ms on either side. Audio after it may move. Anything else that the change edits needs its own choice, even as part of the same operation.

## Removed

## Decisions

- @spec(CUE-528) A repair can change audio up to 250 ms before and after the issue's range. That leaves room for a fade or a cleaner cut and stays too short to rewrite a neighboring line.

## Notes

Reproduced at `395386e` under the consultative policy. File an issue on 20 ms of a 1,000 ms performance, have the producer choose `edit`, and set an edit with `issue=` that keeps only 40 ms. The change has no `needs` and applies.

`soundRemedyMatches` in `packages/cue/internal/project/script_issue_changes.go` accepts any operation that touches the issue's range. `checkSoundIssues` then marks the whole scene as covered, and `applyIssueCoverage` in `editorial_scope.go` removes the need for a choice. The existing eval for CUE-528 only tries a second, separate operation.

Cover a cut inside the range that moves later audio, a fade that ends just inside and just outside the 250 ms, a level change of a sound that plays well beyond the issue, and an issue that spans the whole scene. `regenerate` and the delegated policy stay as they are.
