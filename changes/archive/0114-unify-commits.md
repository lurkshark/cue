---
module: cue
phase: applied
run: 20261227T224051-9071191f43cc2d67a2acb7c9
---

## Motivation

`SYSTEM.md` sets one rule for content edits, whichever command or script makes them. Today each command that edits a scene or voice card has its own code to check and save it, and scripts have another copy. A rule added to one copy is missing from the others, which is how `cue import scene` came to accept edits that a script refuses.

Move these commands onto the save path that scripts use. The next change adds the producer rule there once.

## Interface

No visible change. Every command keeps its output, errors, revisions and history.

## Added

## Modified

## Removed

## Decisions

## Notes

Start with the commands that write what a script can already stage: `import scene`, `import voice`, `retire` and `restore`. Each can open its write transaction as it does now, check its base revision, stage one edit on a `WorkingCopy` over that transaction, and save it. `validateProposal` already builds a working copy over a write transaction. `RunCommit.writeEdits` needs only the new revision from its receipt, so a command can call the same function without creating a run receipt.

A scratch version of this passes every existing eval.

Keep these differences, which the evals do not all cover:

- `cue add-scene` stores a scene with no script, so a later import needs no `--base`. A scripted scene stores a script.
- An import that changes nothing returns the current revision and writes nothing.
- `cue restore` accepts a scene whose sound cue is named `performance` under a layered strategy, and `cue status` then reports the clash. `project.restore_scene` refuses it. Do not carry that refusal over to the command.

Applying a reading and switching a recording have no staged form in scripts. Leave how they write alone. They need to call the producer check from the next change, so keep it callable from any write transaction.

- Command transactions and script commits now use WorkingCopy.writeEdits. The add-scene placeholder retains a NULL script and command membership changes skip the script-only job check. Focused scene book, voice, document and working copy evals passed.
## Provenance

- impl 2026-12-27T22:45:04.49215916Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1593 failing=0 passing=1593

