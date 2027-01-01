---
module: requests
phase: applied
run: 20261231T225955-8d4eea25b65413314680f66b
---

## Motivation

What a model is asked to say is worked out from the script, the acting directions and the glossary. That code never touches the project catalog. A module for it can be tested with plain values, and the whole request compiler can follow.

## Interface

Given a line of dialogue, its direction and the glossary readings, the package returns the spoken text and the directed text. It can also find every use of a term in a list of lines, and list the other spellings of a term that differ only in case.

## Added

### REQ-001
A term MUST match only as a whole word or phrase, with Unicode letters, next to punctuation and at the start or end of a line. Part of a longer word never matches, and neither does a plural or another form.

### REQ-002
A reading MUST replace every exact, case-sensitive match in the spoken text. Where two terms overlap, the longest wins. Script spelling and punctuation outside a match stay as they are.

### REQ-003
Acting directions inside a line MUST stay next to the words they belong to. A direction that falls inside a phrase with a reading fails with an error that names the phrase.

### REQ-004
Listing other spellings MUST return each spelling of the whole term that differs only in upper and lower case, once, in the order of the lines, with the lines that contain it.

### REQ-005
Taking a short phrase around one use of a term MUST return neighboring whole words that contain the use, no longer than the given number of words. If the term occurs more than once and no use is named, it fails and lists the uses.

## Modified

## Removed

## Decisions

- Acting tags next to a matched phrase are preserved. A tag inside the phrase blocks the substitution on that line, and a reading with blocked lines can't be applied.

- Apply readings to each line from left to right in one pass, using the longest match at each position. Inserted readings are verbatim and are never substituted again.

- Never apply a reading to other spellings or capitalizations automatically, because `US` and `us` are different words.

- A use identifies its zero-based input line and half-open UTF-8 byte range. An excerpt can select a use by its range in the supplied line.

- When multiple case spellings first occur on the same line, list them in their order of appearance on that line.

- If duplicate readings are supplied for the same exact term, use the first entry.

- Excerpts try up to five neighboring words on each side, starting on the left. Count words in the source excerpt and keep substitutions intact at its edges.

## Notes

Copy `glossary_match.go`, `contextualExcerpt` in `line_test_quote.go` and `transcriptWords` in `transcript_match.go` from `packages/cue/internal/project`. Later changes in `cue` delete the originals. `representative_excerpt.go` stays, because comparing voices uses it.

- With `CGO_ENABLED=0` and provider keys unset, `go test ./packages/requests/... -run '^Test_REQ_00[1-5]_' -count=1 -v` compiled and ran. Each of REQ-001 through REQ-005 failed on a behavioral assertion against the stubs.
- Replace the temporary behavior in `packages/requests/internal/dialogue/readings.go` during implementation. The facade exposes plain values for the request compiler and glossary.
- All REQ-001 through REQ-005 evals passed after implementation with the same command and environment. `git diff --check` passed.

## Provenance

- evals 2026-12-31T23:03:25.295017352Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=11 failing=10 passing=1
- audit 2026-12-31T23:03:39.729618126Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T23:07:30.556044876Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=11 failing=0 passing=11

## Audit

No findings; checked REQ-001, REQ-002, REQ-003, REQ-004, REQ-005
