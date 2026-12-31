---
module: cue
---

## Motivation

Names and unusual words have to sound the same across scenes and voices. Agents need to find every use of a term, set several readings together and see what each reading changes (#57).

## Interface

`project.glossary.set(term, reading)`, `remove(term)`, `find(term, also=[...])`, `suggestions()` and `add_note(term, voice, reading, reason)`. `project.glossary.readings` lists the entries.

## Added

### new:was-cue-044
`suggestions()` MUST list likely names and unusual terms from active scenes. `find(term)` returns every whole-word use of any phrase, in script order, with its scene, line, voice and the lines around it. It never matches part of a longer word. `also` adds aliases and other forms to the search, and each use says which form it is.

### new:was-cue-045
A reading MUST change only the words sent to a model or shown as spoken, never the script. Readings match case, and the longest phrase wins where two overlap. A reading that would split an acting direction fails and names the line.

### new:was-cue-183
A note MUST record that one voice says a term differently on purpose, with a reason. `find` marks that voice's uses with the note. A new note for the same term and voice replaces it, and the old one stays in the history.

### new:was-cue-321
`find(term)` and the impact of a reading MUST list every other spelling of the term in active dialogue that differs only in case, with its number of uses and its reading, if any. Listing a spelling never changes it.

### new:readings-together
Readings set in one script MUST be applied together. The impact shows each affected line as it is spoken before and after, once per line, however many readings touch it.

## Modified

## Removed

## Decisions

- Suggest glossary terms from capitalization, name particles, word length and Unicode spelling in active dialogue, including drafts. Exact lookup is case-sensitive and finds whole phrases by Unicode letters, numbers, marks, connectors and internal apostrophes.

- A glossary change affects only scenes whose spoken text changes. If no spoken text changes, no scene needs review or new recordings.

- A note about a different reading applies to one voice and one term.

## Notes
