---
module: cue
phase: applied
run: 20261222T140735-2db0d140d4d3ed7774fa611c
---

## Motivation

A director should be able to ask a new question about the production without dumping a whole project.

## Interface

cue eval EXPR, cue run FILE.star|-, cue api [TOPIC]. Use embedded Go Starlark with the shared resolver.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-070
eval MUST return one JSON value. Expose project.title, project.scenes, project.scene(id), project.voice(id), scene.id, scene.cues, scene.stale, scene.take(job) and project.revision with stable identities. Comprehensions and filtering MUST see the same ordered state as commands. Reject unknown IDs with subject and guidance.

### CUE-071
Run stdin and caller-relative files with functions, loops and comprehensions. Return only explicit report(value[, fields=...]) results in order plus compact execution metadata. Project location follows --project and cwd independently of script path. A user failure MUST return line and operation without publishing staged state.

### CUE-072
api MUST list available object families, accepted arguments, return types, units, modes and runnable examples for implemented symbols. Topic lookup outside a project MUST work without evaluating files. Unknown symbols suggest valid names. Extend the registry with later operations.

## Modified

## Removed

## Decisions

- `project.title` reads the current title answer. Script object IDs are bare catalog IDs. An explicit scene lookup can read a retired scene, while `project.scenes` follows the active playback order.
- `scene.take(job)` returns the job's current raw selection or `None` for a recognized job with no selection. Reuse `SCENE_NOT_FOUND`, `VOICE_NOT_FOUND`, and `INVALID_RECORDING_JOB` for missing scenes, voices, and unknown jobs, with the failed selector in `error.subject`.
- `scene.stale` includes a scene whose earlier approval has lost coverage after a script change. A scene with current approved inputs reports false.
- A plain `run` receipt includes project identity, content revision, `mode: "preview"`, and a `reports` array. Field projection uses the requested `fields` and parallel column positions in each row of `rows`.
- A hosted lookup failure in a script adds `error.line` and `error.operation` to its diagnostic. The line is one-based and identifies the failed call, including within a function.
- `cue api` returns callable or browsable topic names in `families`. A family or symbol lookup returns `symbols` entries with `name`, `signature`, `returns`, `modes`, `units` where applicable, and `examples` with runnable `args` and optional `stdin`.
- Object member topics use their family name, as in `project.scene` and `Scene.take`. Unknown topics return `API_SYMBOL_NOT_FOUND` with the topic as the subject and a valid nearby name in the hint.
- Hosted objects serialize as their bare ID, type, and content revision. Cue summaries also include the owning scene ID, and unset cue times return `None`.
- Each report captures its value at the call. Generic Starlark failures use `SCRIPT_FAILED`, and parse and name resolution errors identify their phase as the operation.
- Hosted source is capped at 1 MiB. The interpreter uses a one-million-step budget and requests cancellation after five seconds.

## Notes

- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_07[012]_' -count=1` compiled and reached `cue.RunWith`. CUE-070 received `USAGE` for `eval`, CUE-071 received `USAGE` for file and stdin `run`, and CUE-072 received `USAGE` for `api` and missing help topics.
- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/... -skip 'Test_CUE_07[012]_' -count=1` passed the preceding module evals. `GOPROXY=off CGO_ENABLED=0 fireweed verify hosted-inspection` passed in the eval phase with existing case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- CUE-071 stages a report before a failing lookup and checks that neither the report nor any project or caller file changes are published. Tests for staged project edits belong to private-working-state, which introduces mutation.
- CUE-070 and CUE-071 can use `packages/cue/internal/entry/run.go` for dispatch and the resolver, new disposable Starlark adapter files under `internal/`, and a read snapshot beside `packages/cue/internal/project/catalog.go` using the existing scene, voice, and recording reads. CUE-072 can use `packages/cue/internal/entry/help.go` and a disposable registry shared with the Starlark adapter. The retained facade compiled without a stub.
- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_07[012]_' -count=1` passed. `GOPROXY=off CGO_ENABLED=0 fireweed verify hosted-inspection` passed in the impl phase with the existing case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- An offline executable smoke check ran all 22 advertised examples and verified stable object equality. Additional checks confirmed exact serialization of a large integer, top-level loops, ordered report snapshots, tuple field projection, report discard after a runtime error, and explicit empty subjects for empty selectors.
## Audit

No findings; checked CUE-070, CUE-071, CUE-072
## Provenance

- evals 2026-12-22T14:12:57.03718Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=470 failing=23 passing=442
- audit 2026-12-22T14:13:21.832082Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T14:23:18.835229Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=476 failing=0 passing=471

