---
bases:
    CUE-445: b5c24640
    CUE-447: 1736395d
module: cue
---

## Motivation

A recurring theme needs one identity and several recordings even before the editor knows every entrance. Attaching it to the first scene would lose that connection when the scene is retired.

## Interface

Add `project.add_piece(id, brief=..., duration_ms=...)`, `project.pieces`, `project.piece(id)`, `piece.update`, `piece.history()`, `piece.add_take(files[...].audio, id=...)`, `piece.takes`, `piece.selected_take` and `piece.select_take(take)`. Use existing take listening operations. A library entry alone never requests a recording.

## Added

### new:piece-revision
A project piece MUST have a unique stable ID, nonblank brief and positive target duration. Read back staged changes. Updating named fields preserves others and records history only for a real change. Reject invalid fields before saving. An unused piece adds nothing to scene readiness or production totals.

### new:piece-takes
A piece MUST accept multiple verified nonsilent WAV or MP3 takes retaining original bytes, measured duration, source, ID and brief revision. A supplied take has no generation receipt or charge. Scope automatically assigned take IDs to the piece. Allow audition before selection. Keep the first candidate unselected. Only an explicit choice of that piece's own take changes the selection.

### new:piece-integrity
Copy, backup and storage verification MUST include selected and alternate score recordings and their provenance. A damaged selection stays identifiable without automatic substitution. Earlier takes survive brief changes, selection and restarts. Preserve the independent copy and backup rules for purchasing and permissions.

## Modified

### CUE-445
The first imported take added for a scene job MUST become selected. Keep the existing exceptions for late provider results. A later one stays available without changing selection. Scope automatic scene take IDs by scene and job. A silent or damaged recording, absent scene job or ID in use for other audio fails. A project piece is a distinct target whose candidates require explicit selection.

### CUE-447
A scene take MUST keep its original scene text in `take.script`. Passing that text to `set_script` and selecting the take brings back an earlier performance together with its words. A project piece take instead retains its piece ID, brief and requested length at recording time, independent of scene text.

## Removed

## Removed decisions

- takes-and-sounds: A take added without an explicit ID receives a generated ID scoped by scene and recording job.

## Decisions

## Notes

Exercise two pieces with the same brief and different IDs. Reject selection across pieces. Listen to a retained candidate after deleting the caller's original file. Check a copied project and backup without grants. No provider is needed.
