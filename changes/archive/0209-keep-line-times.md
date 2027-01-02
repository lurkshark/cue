---
fixes:
    - CUE-431
    - CUE-447
module: cue
phase: applied
run: 20270102T010420-76dc1895753c20f59e7a41b1
---

## Motivation

A director exports a scene's script, corrects one word and sets it again. Every start time that was given to a line disappears without a message, and the recording request changes with it. An existing recording then no longer matches, so the scene could be paid for twice.

## Interface

A line in a script text can carry its start time, in the same form as a sound or a pause. It goes after the ID and before the direction.

```text
@iris #iris-01 at 500ms (warm)
Dad had a particular way of ringing the bell.
```

`scene.script.text`, `cue export` and `take.script` write it for each line that has one, and `set_script` reads it. Leaving it out of the text removes the start time, as it does for a sound. A malformed or negative time fails like any other bad line.

## Added

## Modified

## Removed

## Decisions

- @spec(CUE-431) A line's start time is written as `at Nms` between its ID and its direction, as it is for sounds and pauses.

## Notes

Reproduced at `395386e`. Add a line with `scene.say(..., at_ms=100)`, then run `scene.set_script(scene.script.text)`. The run saves a change that removes `at_ms` and changes the request digest, although CUE-431 says it stages nothing.

`ScriptText` in `packages/cue/internal/project/screenplay.go` writes `StartMS` only for the other kinds of cue, and `dialogueHeader` has no syntax for it. Check lines with and without a direction, an ID or a time, and a direction that itself contains `at 500ms`. Compare the request digest before and after the round trip, and go back to an earlier take with its `take.script`. Update the script format in `cue help`.

The offline evals failed on the baseline at both assigned IDs. CUE-431 saved a change, cleared the dialogue starts and changed the compiled request digest after a direct round trip. The export dropped the start on a one-word edit, and the parser refused a timed line without an ID. CUE-447 restored the earlier words and selection with a null start in place of 620 ms. The invalid-time diagnostics and both existing untimed tests passed.

The scene script, exports and take snapshots already share `ScriptText`. The formatter and parser are in `packages/cue/internal/project/screenplay.go`. The `scene.set_script` operation help is in `packages/cue/internal/scripthost/scene_members.go`, and the recording workflow help is in `packages/cue/internal/command/workflow_help.go`.

`fireweed verify --quick` passed offline with CGO disabled, including the timed script and export round trips, invalid starts, and restoration from an earlier take.

## Provenance

- evals 2027-01-02T01:09:18.699832288Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1225 failing=4 passing=1221
- audit 2027-01-02T01:10:06.987673274Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T01:15:13.680574423Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1225 failing=0 passing=1225

## Audit

No findings; checked CUE-431, CUE-447
