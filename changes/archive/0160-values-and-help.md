---
audit_rounds: 1
module: cue
phase: applied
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

- @spec(CUE-400) A missing, foreign or expired continuation returns `PAGE_UNAVAILABLE`. Continuations are reusable until expiration and do not advance the content revision.
- @spec(CUE-402) A single command match that is missing only its final letter retains the CUE-018 unknown-help diagnostic. Search terms can match multiple words across a name and description.

## Notes

- Cue registers summaries on host objects. A syntax-tree pass adapts `.summary` selectors on native Starlark lists and dictionaries at the host boundary, preserving source lines and their built-in iteration and indexing. Collection and impact summaries share the report projection.
- Snapshot pages are stored in the project catalog. Run pages and staged changes publish in one transaction, and expired pages are discarded when new continuations are saved.
- Focused offline verification passed with `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(018|387|388|399|400|401|402|403|404|405)_' -count=1` and provider keys unset.

- Public CLI fail-first covered all seven IDs. The baseline lacks operation help and the overview, returns `USAGE` for a search term, lacks a suggestion for a misspelled change ID, rejects oversized list results and does not support projected reports or summaries. The baseline already supplies the tested method and argument suggestions.
- The audit correction checks default project and change results for unrequested fields. Further cases populate an actual script, compiled request and synthetic recording before testing that their detailed values stay out of default `eval` and `report` results. The scene summary eval compares both a scene and its ordered collection, with and without field selection.
- The targeted audit correction run used `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(401|405)_' -count=1 -v` with provider keys unset. Default project and change results passed the omission check on the baseline. The existing projection and summary checks failed on the missing `report` argument and `summary` methods respectively.
- Fireweed v0.3.2 rejects changes to approved `conditional_cases` metadata. These cases skip while their prerequisite public routes are unavailable. Both IDs have reachable coverage in this change.

  | Eval | Prerequisite |
  | --- | --- |
  | `Test_CUE_401_DefaultSceneResultsOmitFullScript` | `write-scenes` supplies scene creation and scripts. |
  | `Test_CUE_401_DefaultRecordingRequestResultsOmitPromptAndDigest` | `plan-recordings` supplies compilation and its request values. |
  | `Test_CUE_401_DefaultTakeResultsOmitDigestAndSamples` | `takes-and-sounds` supplies synthetic take import and audio values. |
  | `Test_CUE_405_SceneAndSceneCollectionSummariesMatchReports` | `write-scenes` supplies scene creation and its collection. |

- Implementation can extend the command help and script diagnostics under `internal/command`, and result projection, pagination and script bindings under `internal/scripthost`. Project-level continuation storage can live under `internal/project`. The public Go command boundary stays unchanged.
## Provenance

- evals 2026-12-31T22:21:00.321205475Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=156 failing=41 passing=107
- audit 2026-12-31T22:21:27.982425872Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2026-12-31T22:26:35.507103076Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=164 failing=41 passing=111
- audit 2026-12-31T22:26:54.171697083Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T22:37:03.384264906Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=168 failing=0 passing=156

## Audit

No findings; checked CUE-399, CUE-400, CUE-401, CUE-402, CUE-403, CUE-404, CUE-405
