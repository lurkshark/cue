---
module: cue
---

## Motivation

An agent should learn an operation from one lookup and get a compact answer from one query. Today `help` and `api` split that knowledge, and many operations return raw dictionaries with their own shapes.

## Interface

- `cue help NAME` accepts a command, a workflow topic, a script namespace or a script operation such as `Audio.insert`.
- `report(value, fields=[...])` and `cue eval` encode project objects and collections the same way.
- `page(id)` returns the next part of a long result.

## Added

### new:was-cue-072
`cue help NAME` MUST describe every script operation with its signature, return type, units, effects, error codes and an example. The example runs as written or says what the project needs first. It works outside a project.

### new:was-cue-075
A result too large to return MUST give its first part with `total`, `omitted` and `next`, the ID of the next page. `cue eval 'page("ID")'` returns the rest from the same revision. An expired page, or one from another project, fails and says to run the query again.

### new:object-encoding
A project object in a result MUST be encoded as its `ref`, `revision` and summary fields. A collection is a list of these. `fields` selects columns and returns `fields` and `rows`. Full scripts, prompts, digests and samples appear only when a script asks for that value.

### new:help-search
`cue help` with words that name no topic MUST return the topics and operations whose name or description contains them, best match first. If nothing matches, it fails with `USAGE` and suggests the closest names.

### new:nearest-names
An unknown method, argument or object ID in a script MUST fail with the line, the name and the closest valid names of the same kind.

### new:help-namespaces
`cue help` MUST show one complete working script, the script namespaces and the workflow topics besides `usage`. It stays under 8 KB.

### new:summaries
`summary(fields=None)` MUST work on every project object, collection and impact, and return the same fields that `report` gives. Objects that later changes add follow the same rule.

## Modified

## Removed

## Decisions

- @spec(new:object-encoding) Times in results are milliseconds with names that end in `_ms`, and exact positions are frames with names that end in `_frame` or `_frames`.

## Notes
