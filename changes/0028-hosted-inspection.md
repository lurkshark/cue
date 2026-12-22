---
module: cue
---

## Motivation

A director should be able to ask a new question about the production without dumping a whole project.

## Interface

cue eval EXPR, cue run FILE.star|-, cue api [TOPIC]. Use embedded Go Starlark with the shared resolver.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:hosted-inspection-query
eval MUST return one JSON value. Expose project.title, project.scenes, project.scene(id), project.voice(id), scene.id, scene.cues, scene.stale, scene.take(job) and project.revision with stable identities. Comprehensions and filtering MUST see the same ordered state as commands. Reject unknown IDs with subject and guidance.

### new:hosted-inspection-run
Run stdin and caller-relative files with functions, loops and comprehensions. Return only explicit report(value[, fields=...]) results in order plus compact execution metadata. Project location follows --project and cwd independently of script path. A user failure MUST return line and operation without publishing staged state.

### new:hosted-inspection-api
api MUST list available object families, accepted arguments, return types, units, modes and runnable examples for implemented symbols. Topic lookup outside a project MUST work without evaluating files. Unknown symbols suggest valid names. Extend the registry with later operations.

## Modified

## Removed

## Decisions
