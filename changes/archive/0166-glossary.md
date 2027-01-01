---
module: cue
phase: applied
run: 20270101T003129-75b14a901743bf394af7ec3d
---

## Motivation

Names and unusual words have to sound the same across scenes and voices. Agents need to find every use of a term, set several readings together and see what each reading changes (#57).

## Interface

`project.glossary.set(term, reading)`, `remove(term)`, `find(term, also=[...])`, `suggestions()` and `add_note(term, voice, reading, reason)`. `project.glossary.readings` lists the entries.

## Added

### CUE-439
`suggestions()` MUST list likely names and unusual terms from active scenes. `find(term)` returns every whole-word use of any phrase, in script order, with its scene, line, voice and the lines around it. It never matches part of a longer word. `also` adds aliases and other forms to the search, and each use says which form it is.

### CUE-440
A reading MUST change only the words sent to a model or shown as spoken, never the script. Readings match case, and the longest phrase wins where two overlap. A reading that would split an acting direction fails and names the line.

### CUE-441
A note MUST record that one voice says a term differently on purpose, with a reason. `find` marks that voice's uses with the note. A new note for the same term and voice replaces it, and the old one stays in the history.

### CUE-442
`find(term)` and the impact of a reading MUST list every other spelling of the term in active dialogue that differs only in case, with its number of uses and its reading, if any. Listing a spelling never changes it.

### CUE-443
Readings set in one script MUST be applied together. The impact shows each affected line as it is spoken before and after, once per line, however many readings touch it.

## Modified

## Removed

## Decisions

- Suggest glossary terms from capitalization, name particles, word length and Unicode spelling in active dialogue, including drafts. Exact lookup is case-sensitive and finds whole phrases by Unicode letters, numbers, marks, connectors and internal apostrophes.

- A glossary change affects only scenes whose spoken text changes. If no spoken text changes, no scene needs review or new recordings.

- A note about a different reading applies to one voice and one term.

- Suggestions and readings are lists of entries with a `term` field. A reading entry adds `reading`. A find result lists `matches`, each with its `form`, scene reference, cue ID, voice ID, canonical `text`, and the previous and next dialogue in the same scene as `before` and `after`.

- A find match carries the current `note` when there is one for its form and voice. The find result includes `note_history` with all versions for the searched terms, oldest first, and each note gives its term, voice ID, reading, and reason.

- A `case_variants` entry gives `term`, `count`, and the spelling's own `reading` when present. Find returns these entries in a list. Impact groups the lists by the exact term of each staged reading.

- Reading edits identify `reading` in `changed_fields`. Impact lists `spoken_changes` in playback and cue order, with the scene reference, cue ID, and spoken `before` and `after` text.

- A pronunciation note can be added for an existing voice before the term appears in dialogue. Adding a note stages a `pronunciation_note` field change.

- Reading impact shows each case variant's working reading, including variants updated in the same batch.

## Notes

- Offline fail-first through the public command facade built and reached seven failing cases across CUE-439 through CUE-443. The baseline has no `project.glossary` attribute. The command was `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(439|44[0-3])_' -count=1` with `OPENROUTER_API_KEY` and `FAL_KEY` unset.
- The public impact preview provides the spoken projection for CUE-440. The public request compiler is scheduled for `plan-recordings`.
- The retained Go facade supports the evals. Script bindings and help are implementation-writable in `packages/cue/internal/scripthost/`, and lookup, staging, storage, impact, and commit behavior are implementation-writable in `packages/cue/internal/project/`.
- The seven frozen glossary cases pass with CGO disabled and provider credentials unset. A public CLI smoke check also covered help, summaries, left-to-right matching, candidate snapshots, stale collection reads, independent edits, and staged note visibility.
## Provenance

- evals 2027-01-01T00:36:12.392728199Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=337 failing=7 passing=317
- audit 2027-01-01T00:36:37.829487669Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T00:46:44.693784966Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=337 failing=0 passing=324

## Audit

No findings; checked CUE-439, CUE-440, CUE-441, CUE-442, CUE-443
