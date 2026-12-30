---
module: cue
---

## Motivation

The 27-scene production checked its spacing in Cue, then added scene gain, fades, music and a closing tail in an external tool. Cue can already do all of that in a script. Its help makes this hard to find: `cue api Program` says that a sound can be placed relative to a chapter, but no help lists the fields for it, and the errors for a wrong guess point elsewhere. An agent that has a gap plan should be led to the script that finishes the mix.

The same director repeatedly cut down a 43 KB `cue status` to find the unfinished scenes and the budget, sometimes with `head -c`, which can drop an error. A short script query already answers that.

## Interface

No new commands or fields. This covers `cue api Program`, `cue help program`, `cue help assemble`, `cue help status`, `cue api project.status`, two error hints and one `next` task.

## Added

### new:program-placement-fields
`cue api Program.set_edit` MUST list every field that a program placement and a transition accept, with units, and say which are required. It says that `at_ms` is an absolute time and that `chapter` with a signed `offset_ms` counts from the chapter's start. Its example places one sound that leads into a chapter and is runnable in a project with the documented recordings.

### new:program-pin-source
The same help MUST say that a dry pin is the chapter's `dry_digest` from `cue program --check`, and that a scene edit has to be applied before its new digest can be read there.

### new:gap-plan-scope
`cue help program` MUST say that a JSON plan sets only the gaps, and that scene levels, fades, music and a closing sound go into a script. It names `cue help assemble` in the same place.

### new:mix-error-hints
When a JSON plan contains a key that only a script can set, or an unknown key, the hint of `INVALID_PROGRAM_PLAN` MUST name the plan's two fields and `cue help assemble`. When a placement in a program edit is rejected, the hint of `INVALID_PLACEMENT` names `cue api Program.set_edit`. A rejected scene placement still names `cue api Scene.place`.

### new:assemble-finds-music
`cue help assemble` MUST mention music under a scene change, a closing sound that extends the program past the last scene, and a silent tail, and say how each is done. For a silent tail, the closing sound's file ends in silence.

### new:next-before-first-render
When `next` leads to the first program render, its `task` MUST say to add any scene levels, fades and music first, and `learn` includes `assemble`. `next_args` stays the same.

### new:status-query
`cue help status` and `cue api project.status` MUST each give one `cue eval` example that returns the scenes that aren't recorded yet, the budget and the jobs whose charge is unsettled. It works as written in any project, returns empty lists when there is nothing to report, and its output doesn't grow with finished scenes or settled jobs.

## Modified

## Removed

## Decisions

- program-mix-help: The JSON plan stays limited to gaps. One place for the rest of the mix keeps its preview, history and undo the same for every edit.

- program-mix-help: There is no compact mode for `status`. A script query returns only what the caller asks for, and a new mode would need its own rules for what to leave out.

## Notes

From issues #51 and #40. The mix in #51 was rebuilt in a two-scene project to check that it can be done. A script set a scene's gain and end fade. After that was applied, a second script set the gap, music leading into scene 02 and a closing sound with a silent end. The preview, the applied script and `check program --loudness -16 --true-peak -1.5` gave the same master.

The fields are read in `parseProgramEdit` in `project/program_edit.go`. The help for `Program` is in `hosted/registry.go`, the hints are in `entry/run.go`, and the task is in `productionAction` in `entry/resume.go`.

If change 0147 is implemented first, the field list includes its `anchor`.
