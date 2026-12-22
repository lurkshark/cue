---
module: cue
phase: applied
run: 20261222T113001-4a21813d21309d633d02b4fc
---

## Motivation

In Averoigne, a place or a lowercase word could vary as easily as a person's name.

## Interface

cue terms [--find TEXT]; cue terms --set TERM READING | --remove TERM [--apply --base REV].

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-044
Inventory MUST suggest people, places, named things and unusual terms across ordered scenes. Exact phrase lookup MUST also find arbitrary lowercase and Unicode terms, with cue, speaker and adjacent dialogue. Avoid accidental substring replacement inside another word.

### CUE-045
Setting or removing a reading MUST first preview affected scenes, speakers and before/after lines. Explicit apply at a current base MUST persist case-sensitive longest whole-phrase substitutions in spoken text only. Preserve script spelling and punctuation and reject invalid markup, conflicts and stale application. Both operations are previews by default. Show any blocked substitutions and never partially apply a batch.

## Modified

## Removed

## Decisions

- Inventory exposes `suggestions` with a `term` for each candidate in first-appearance order. Lookup returns `matches` in active scene and cue order, with `scene`, `cue`, bare `voice`, canonical `text`, and the preceding and following dialogue in the same scene as `before` and `after`.

- A reading preview returns `changes` in scene and cue order, with `scene`, `cue`, bare `voice`, and the full spoken line `before` and `after`. The before and after lines use the current and proposed glossaries respectively, so removing a longer phrase can expose a shorter reading and setting an existing term can update its reading.

- A reading accepts plain text. Acting tags adjacent to a matched phrase are preserved, while a tag inside the phrase blocks that substitution. A preview can show eligible `changes` alongside `blocked` entries that give `scene`, `cue`, `voice`, and `reason`. Applying a blocked preview fails and returns the blocked entries with the diagnostic.

- Inventory uses capitalization, name particles, word length, and Unicode spelling as local heuristics over active dialogue, including drafts. Exact lookup matches case and uses Unicode letters, numbers, marks, connectors, and internal apostrophes to find whole phrases.

- Substitution scans each line from left to right and uses the longest match at a given position. Inserted readings are used verbatim in a single pass. Setting an identical reading or removing an absent entry reuses the current revision.

## Notes

- The focused Go run compiled and failed all five new evals across CUE-044 and CUE-045. The current CLI returns `USAGE` for `cue terms` and reports an unknown help topic for `cue help terms`.

- The existing Go suite passed with CUE-044 and CUE-045 excluded. `fireweed verify reading-glossary` passed in the evals phase. Both checks ran with CGO disabled and `GOPROXY=off`. Fireweed reported the existing case-count warnings for CUE-005, CUE-013, and CUE-018.

- Command dispatch and help are implementation-writable in `packages/cue/internal/entry/run.go` and `help.go`. Glossary matching, previews, and transactional updates can live in disposable files in `packages/cue/internal/project/` alongside `scene_store.go` and `scene_context.go`, which already provide scene order and glossary storage and reads. The retained command boundary already builds, so no new stub is needed.

- Implementation passed the focused glossary and scene context evals, `go test ./... -count=1`, and `fireweed verify reading-glossary` with CGO disabled and `GOPROXY=off`. A binary smoke check exercised concurrent applies at one revision, no-op retries, and blocked markup. Fireweed reported the existing case-count warnings for CUE-005, CUE-013, and CUE-018.

## Audit

No findings; checked CUE-044, CUE-045
## Provenance

- evals 2026-12-22T11:34:35.230637Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=259 failing=5 passing=250
- audit 2026-12-22T11:34:59.452496Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T11:41:53.893Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=269 failing=0 passing=266

