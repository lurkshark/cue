---
module: cue
phase: applied
run: 20261227T225812-270036de2c6ef4b693b5e31e
---

## Motivation

A director working in a script must be able to write a complete scene. Scripts can add dialogue, sound effects and pauses to the end of a scene. They cannot set the beat or notes, add ambience or music, give a cue a start time, change a delivery direction, reorder or remove cues, or mark a draft ready. For any of these the agent has to leave the script, write a JSON file and run `cue import scene`. That splits one change into two saves and skips the script's preview.

## Interface

`scene.script.document()` returns a dict in the JSON shape that `cue import scene` accepts. It works in `eval` and `run`.

`scene.set_document(document)` stages a dict of that shape as the scene's whole document. It works in `run`:

```python
scene = project.scene("01")
document = scene.script.document()
document["beat"] = "Lina hears the call twice."
document["cues"].insert(0, {"id": "wind", "kind": "ambience",
    "description": "Low wind", "duration_ms": 12000, "start_ms": 0})
scene.set_document(document)
```

## Added

### CUE-264
`scene.script.document()` MUST return the scene's current document, including staged edits, in the shape `cue import scene` accepts. Saving it as JSON and importing it changes nothing. Changing the returned dict has no effect until the script passes it to `set_document`.

### CUE-265
`scene.set_document(document)` MUST replace the scene's whole document. Applying it saves the same scene as `cue import scene` with the same JSON. Later reads, the preview's impact and other staged edits in the run use the new document. An identical document stages no change.

### CUE-266
`set_document` MUST accept and refuse the same documents as `cue import scene`, with the same error code and the offending cue or field named. It also accepts voices added earlier in the run. A refused document or a retired scene fails the run and saves nothing.

## Modified

## Removed

## Decisions

The script document includes empty lists for cues and turns so a script can append to either in a new draft. As in the stored JSON, an empty list and an omitted list describe the same scene.

## Notes

Needs the change that moves scene commands onto the save path that scripts use, so both routes share one staging function. The producer rule for recorded scenes then applies to `set_document` with no extra work.

One method that takes the whole document covers every scene field, including fields added later. `project.issue` already takes a report dict in the command's format and shows how to encode and charge it against the run's limits.

`sceneInput.validate` looks up voices in the catalog, so it cannot see a voice staged by the same script. A scratch version passes the lookup in as a function. That version also ran `validateSceneJobs`, which refuses a sound cue named `performance` under a layered strategy. `cue import scene` accepts that scene and `cue status` reports the clash, so leave that check out.

Keep `say`, `effect` and `pause`. They stay the shortest way to append a cue. Add both members to `cue api` with runnable examples.

The focused evals for CUE-264 through CUE-266 built and failed on the missing document methods and API entries. Implementation can update internal/hosted/script_authoring.go and registry.go for the two members, and internal/project/scene_input.go and scene.go for shared decoding, staging and voice lookup.
## Audit

No findings; checked CUE-264, CUE-265, CUE-266
## Provenance

- evals 2026-12-27T23:04:13.188790163Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1614 failing=6 passing=1608
- audit 2026-12-27T23:04:32.461024944Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T23:09:18.457861066Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1614 failing=0 passing=1614

