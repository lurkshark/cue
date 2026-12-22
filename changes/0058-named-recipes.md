---
module: cue
---

## Motivation

A reusable room treatment should be discoverable by a new director without retyping a script.

## Interface

cue register @project/NAME, cue api recipes|libraries, cue show @project/NAME or @project/lib/NAME, cue run @project/NAME --arg KEY=VALUE. Use recipes/NAME.star and lib/NAME.star.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### new:named-recipes-pin
Read a # cue JSON header with API version, description, capabilities and typed arguments. Resolve explicit project:lib/NAME.star imports. Registration MUST pin exact source and transitive digests. List and inspect without execution. Named runs keep the committed version until re-registration. Unregistered file runs use current files.

### new:named-recipes-inputs
Cue MUST validate required string, bool, int and number arguments with defaults and numeric ranges before calling the recipe. Treat argument values only as data. Reject repeated, extra, missing and incompatible parameters. Include the effective arguments and dependency identities in receipts and retry checks.

## Modified

## Removed

## Decisions
