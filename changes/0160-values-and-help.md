---
audit_rounds: 1
module: cue
phase: evals
run: 20261231T221455-f1ffe2f3951111cbc9446563
---

## Motivation

An agent should learn an operation from one lookup and get a compact answer from one query. Today `help` and `api` split that knowledge, and many operations return raw dictionaries with their own shapes.

## Interface

- `cue help NAME` accepts a command, a workflow topic, a script namespace or a script operation such as `Audio.insert`.
- `report(value, fields=[...])` and `cue eval` encode project objects and collections the same way.
- `page(id)` returns the next part of a long result.

## Added

### CUE-399
`cue help NAME` MUST describe every script operation with its signature, return type, units, effects, error codes and an example. The example runs as written or says what the project needs first. It works outside a project.

### CUE-400
A result too large to return MUST give its first part with `total`, `omitted` and `next`, the ID of the next page. `cue eval 'page("ID")'` returns the rest from the same revision. An expired page, or one from another project, fails and says to run the query again.

### CUE-401
A project object in a result MUST be encoded as its `ref`, `revision` and summary fields. A collection is a list of these. `fields` selects columns and returns `fields` and `rows`. Full scripts, prompts, digests and samples appear only when a script asks for that value.

### CUE-402
`cue help` with words that name no topic MUST return the topics and operations whose name or description contains them, best match first. If nothing matches, it fails with `USAGE` and suggests the closest names.

### CUE-403
An unknown method, argument or object ID in a script MUST fail with the line, the name and the closest valid names of the same kind.

### CUE-404
`cue help` MUST show one complete working script, the script namespaces and the workflow topics besides `usage`. It stays under 8 KB.

### CUE-405
`summary(fields=None)` MUST work on every project object, collection and impact, and return the same fields that `report` gives. Objects that later changes add follow the same rule.

## Modified

## Removed

## Decisions

- @spec(CUE-401) Times in results are milliseconds with names that end in `_ms`, and exact positions are frames with names that end in `_frame` or `_frames`.
- @spec(CUE-399) Operation help returns `signature`, `returns`, `units`, `effects`, `error_codes`, and a Starlark `example`. Examples that require setup identify it under `requires`.
- @spec(CUE-400) Paged lists use `items` and paged tables retain `fields` and `rows`. Continuations can be used across processes in the original project until 15 minutes after the query. A scalar that cannot fit within the result ceiling still fails with `LIMIT_EXCEEDED`.
- @spec(CUE-401) Saved changes expose `expires_at_ms` in the script summary. Keep the existing `expires_at` expiry in raw preview metadata and in the saved change collection for the CUE-398 contract.
- @spec(CUE-402) Search returns a `matches` list. A match in the name ranks ahead of a match only in the description, and search accepts words in one argument or across arguments.
- @spec(CUE-404) The overview returns `example`, `namespaces` and `topics` alongside command `usage`. The `workflow` topic teaches the preview and apply sequence, and `limits` describes script ceilings.

## Notes

- Public CLI fail-first covered all seven IDs. The baseline lacks operation help and the overview, returns `USAGE` for a search term, lacks a suggestion for a misspelled change ID, rejects oversized list results and does not support projected reports or summaries. The baseline already supplies the tested method and argument suggestions.
- Implementation can extend the command help and script diagnostics under `internal/command`, and result projection, pagination and script bindings under `internal/scripthost`. Project-level continuation storage can live under `internal/project`. The public Go command boundary stays unchanged.
## Provenance

- evals 2026-12-31T22:21:00.321205475Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=156 failing=41 passing=107
- audit 2026-12-31T22:21:27.982425872Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0

## Audit

- CUE-401: "Full scripts, prompts, digests and samples appear only when a script asks for that value." — The eval checks that the running script’s source is absent and that explicitly supplied values survive reporting. It never asserts that default project results omit prompts, digests and samples.
- CUE-405: "Objects that later changes add follow the same rule." — The eval compares summaries with reports only for the current value kinds. No assertion checks that comparison for later objects when available, such as scenes and their collection.
