---
audit_rounds: 1
module: cue
phase: applied
run: 20261230T230247-e7a1c836c3b53ed5d677928e
---

## Motivation

A director set readings for `zuvembie` and `zuvembies`. The one-word line `Zuvembies.` still had its original spelling in the prompt, because readings match case. Nothing in the preview or the search pointed this out. The director noticed only when reading the compiled prompt. Without that, the line would have been recorded and paid for with the wrong pronunciation.

## Interface

`case_variants` in the results of `terms --find`, `terms --set` and `terms --remove`. Each entry has the `term` as it is spelled in the script, its `reading` if it has one, and `lines` with `scene`, `cue` and `voice`.

## Added

### CUE-321
`terms --find TERM` and the preview and result of `terms --set TERM READING` and `terms --remove TERM` MUST list every other spelling of the whole term in active dialogue that differs only in upper and lower case. Drafts are included and retired scenes are not. Spellings and lines are in script order, and the list is empty when there are none.

### CUE-322
An entry MUST give the `reading` that the glossary has for exactly that spelling, and leave the field out when there is none. In the preview from `--set`, `guidance` says how many spellings have no reading and that each needs its own `terms --set`.

### CUE-323
Listing a spelling MUST NOT change it. Readings still match case, so a reading for `us` doesn't change `US`. Cue doesn't suggest a reading for a listed spelling. `matches`, `changes`, `impact` and compiled requests are the same as without the list.

### CUE-324
A listed spelling MUST be a whole word or phrase by the same rules as a reading, including next to punctuation and at the start of a line. Part of a longer word is not listed, and neither is a plural or other form of the word.

## Modified

## Removed

## Decisions

- case-variants: Cue doesn't apply a reading to other spellings by itself, because `US` and `us` are different words.

## Notes

Part of issue #57. Applying several readings in one step and grouping plurals are left out. With this list, the director in the issue would have seen `Zuvembies` in the preview for `zuvembies`.

`FindTerm` and `EditReading` in `project/glossary.go` read the active scenes. The boundary rules are `glossaryBoundary` and `glossaryPhraseStarts` in `project/glossary_match.go`. Compare spoken text without acting tags, as `findSceneTerm` does. Changing the case of a letter can change its length in bytes, so don't use offsets from a lowercased copy on the original text.

The focused fail-first command exited 1 on the pre-implementation checkout. All four evals ran in `packages/cue/evals/case_variants_test.go`.

```sh
env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off GOSUMDB=off go test -mod=readonly -count=1 -run '^Test_CUE_32[1-4]_' -v ./packages/cue/evals
```

- CUE-321 received no `case_variants` array in find, preview, or apply, including when an empty array was expected.
- CUE-322 received no entries carrying the exact spellings' readings. The set previews also lacked the missing-reading count and separate `terms --set` instructions.
- CUE-323 received no `US` entry on find, set, or remove. The comparisons for exact matches, changes, impact, and compiled requests passed.
- CUE-324 received no case variants for the whole-word or whole-phrase lookup.

After the audit correction, the same focused command exited 1 again with all four IDs failing for the missing behavior. The CUE-323 guidance assertion also failed when a temporary eval overlay added `Try reading US as uhss.` to the set preview guidance.

The implementation-writable paths are `packages/cue/internal/project/glossary.go` and `packages/cue/internal/project/glossary_match.go` for collecting the active lines and exact readings, and `packages/cue/internal/entry/terms.go` for the command responses and preview guidance. The find response's existing pronunciation-note fields are defined in `packages/cue/internal/project/pronunciation_notes.go`, which is also implementation-writable.
## Audit

No findings; checked CUE-321, CUE-322, CUE-323, CUE-324
## Provenance

- evals 2026-12-30T23:10:33.383545921Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1722 failing=8 passing=1714
- audit 2026-12-30T23:10:58.209823453Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2026-12-30T23:14:47.268130904Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1722 failing=8 passing=1714
- audit 2026-12-30T23:15:05.886030124Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-30T23:19:38.430079271Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1722 failing=0 passing=1722

