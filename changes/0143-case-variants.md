---
module: cue
---

## Motivation

A director set readings for `zuvembie` and `zuvembies`. The one-word line `Zuvembies.` still had its original spelling in the prompt, because readings match case. Nothing in the preview or the search pointed this out. The director noticed only when reading the compiled prompt. Without that, the line would have been recorded and paid for with the wrong pronunciation.

## Interface

`case_variants` in the results of `terms --find`, `terms --set` and `terms --remove`. Each entry has the `term` as it is spelled in the script, its `reading` if it has one, and `lines` with `scene`, `cue` and `voice`.

## Added

### new:list-case-variants
`terms --find TERM` and the preview and result of `terms --set TERM READING` and `terms --remove TERM` MUST list every other spelling of the whole term in active dialogue that differs only in upper and lower case. Drafts are included and retired scenes are not. Spellings and lines are in script order, and the list is empty when there are none.

### new:case-variant-reading
An entry MUST give the `reading` that the glossary has for exactly that spelling, and leave the field out when there is none. In the preview from `--set`, `guidance` says how many spellings have no reading and that each needs its own `terms --set`.

### new:case-variants-only-inform
Listing a spelling MUST NOT change it. Readings still match case, so a reading for `us` doesn't change `US`. Cue doesn't suggest a reading for a listed spelling. `matches`, `changes`, `impact` and compiled requests are the same as without the list.

### new:case-variant-boundaries
A listed spelling MUST be a whole word or phrase by the same rules as a reading, including next to punctuation and at the start of a line. Part of a longer word is not listed, and neither is a plural or other form of the word.

## Modified

## Removed

## Decisions

- case-variants: Cue doesn't apply a reading to other spellings by itself, because `US` and `us` are different words.

## Notes

Part of issue #57. Applying several readings in one step and grouping plurals are left out. With this list, the director in the issue would have seen `Zuvembies` in the preview for `zuvembies`.

`FindTerm` and `EditReading` in `project/glossary.go` read the active scenes. The boundary rules are `glossaryBoundary` and `glossaryPhraseStarts` in `project/glossary_match.go`. Compare spoken text without acting tags, as `findSceneTerm` does. Changing the case of a letter can change its length in bytes, so don't use offsets from a lowercased copy on the original text.
