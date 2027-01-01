---
module: cue
fixes:
  - CUE-638
  - CUE-640
---

## Motivation

A producer reviewing permission for Iris can also authorize Bob's voice for generation by following `cue next voice:iris`. Only Iris appears in the displayed needs. Bob may belong to a different performer.

## Interface

Keep waiting changes discoverable through each voice whose permission they require, even before that voice has a scene. Show the same relevant needs in scoped `project.status` and `cue next`.

When an apply command would require permission outside the displayed scope, direct the caller to review the whole change with `cue next CHANGE`. Never include an undisclosed voice in the suggested permissions. Keep one atomic apply with all required permissions available after reviewing the full change.

## Added

## Modified

## Removed

## Decisions

## Notes

Reproduced at `395386e` with Iris speaking in scene 01 and Bob unused. In one run set a different two-second WAV as the reference for each voice. Leave the change pending.

- `cue next voice:iris` lists only `voice:iris` in `needs`, while `next_args` includes both `--permit-generation bob` and `--permit-generation iris`. Filling in just the reason and executing it sets both references.
- `cue next scene:01` suggests both permissions with neither in the editorial row. `cue next voice:bob` omits the waiting change entirely.
- `cue next CHANGE` lists both voices. Supplying only Iris to `cue apply` correctly fails with `GENERATION_PERMISSION_REQUIRED` for Bob.

Follow the scoped guidance in a fresh process and verify that neither reference is permitted before the whole change is reviewed. Also cover a change requiring permission only for the scoped voice.
