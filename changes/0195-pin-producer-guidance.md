---
module: cue
fixes:
  - CUE-520
---

## Motivation

A producer listens to a voice and sends back an approval. If the director has changed the role in the meantime, following Cue's suggested command can record approval of a version the producer never reviewed. The same gap affects choices about a reported defect.

## Interface

Include `--revision REV` in every `attest decision` command suggested by `cue next` or an issue's remedy choices. Use the project revision presented for review. Preserve the target, verdict, project selection and reason placeholder. Keep the existing revision on commands to choose a saved change.

After a conflicting edit or decision, the suggested command must return `STALE_DECISION` and leave the decision history unchanged. An unrelated edit still allows the reviewed decision.

## Added

## Modified

## Removed

## Decisions

## Notes

Reproduced at `395386e` under the consultative policy. Add a voice named Bob without assigning it to a scene. Save `cue next voice:bob`, then apply `project.voice("bob").set_name("Changed role")`. Substitute a reason in the saved `next_args`. It records `approve` for the changed role. Passing the saved response's `revision` explicitly first rejects exactly this command.

For a recorded scene, file an issue and inspect both `cue next issue:signal` and `cue eval 'project.issue("signal")'`. The suggested producer commands for `edit`, `regenerate` and `accept` lack the revision. Exercise a changed issue and a still-current approval through the printed arguments. Include a delivery approval and a project selected by `--project`.
