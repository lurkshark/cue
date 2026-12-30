---
module: cue
phase: applied
run: 20261230T010451-b392154c273646aa3da6c2a3
---

## Motivation

A director finished a 23-scene drama outside Cue. The timing edits, fades, score placement and gain changes were all made with other tools. Cue can do each of these, but its help covers them one at a time. No example goes from cutting a scene to a finished stereo master.

## Interface

- `cue help assemble` is a guide with the commands in order.
- `cue api examples.assembly` returns the script the guide uses.

## Added

### CUE-302
`examples.assembly` MUST contain one script that cuts scene `01` and joins the cut with a fade, lowers the level of scene `02`, places the sound `bell` twice in the program with one strike running across the change from scene `01` to `02`, and masters the program to a loudness target and true peak limit. It auditions the cut before and after, and the bell across the chapter change. It says what synthetic recordings it needs.

### CUE-303
`cue help assemble` MUST list, in order, the commands to preview the script, apply it, check the program with the same loudness and true peak settings, render it, export the WAV and check the saved master with a cold audit. In a project with the documented recordings, each command works when the exported reference and file path are filled in. No step needs a provider, a key, a grant or an approval.

### CUE-304
The master that the preview reports, the checked program, the render and the exported WAV MUST have the same digest. Applying the script again under a new key changes nothing. The original takes and their selection stay as they were.

### CUE-305
The guide MUST say that publishing and the producer's acceptance are separate steps that it doesn't perform. It also explains that lowering speech or music separately needs a layered scene, because an integrated recording is a single mix.

### CUE-306
`cue help workflows`, `cue help program` and `cue api Program` MUST each name `cue help assemble` or `cue api examples.assembly`. `cue api all` lists the example once.

## Modified

## Removed

## Decisions

- assembly-walkthrough: The guide places the bell by its time in the program, worked out from the length of scene `01`. This needs no digest pins. The script starts from the original takes, so it can be repeated.

## Notes

Part of issue #32. Left out are an example of lowering music under speech and a demonstration of a stale input. CUE-122 covers ducking, and the evals for program edits already cover stale pins.

The script belongs with the other embedded examples in `internal/hosted/examples`. A working version from the prototype:

```python
first = project.scene("01")
second = project.scene("02")
program = project.program

def assemble():
    base = first.take("performance").audio
    first.set_edit(audio.join([base.clip(0, 1000), base.remove(0, 1200)], crossfade_ms=10))
    second.set_edit(second.take("performance").audio.gain(-2))
    change_ms = first.edit.duration_ms
    edit = program.edit()
    edit["placements"] = [
        {"id": "opening-bell", "sound_id": "bell", "at_ms": 0, "gain_db": -6},
        {"id": "bridge-bell", "sound_id": "bell", "at_ms": change_ms - 100, "gain_db": -6},
    ]
    program.set_edit(edit)
    listen(base.clip(500, 1700), label="Before the cut")
    listen(first.edit.audio.clip(500, 1500), label="After the cut")
    master = program.master({"loudness_lufs": -16, "true_peak_dbtp": -1})
    listen(master.clip(change_ms - 500, change_ms + 700), label="Bell across the chapter change")
    report({"scene_01_ms": change_ms, "master": master})

assemble()
```

An existing eval requires every example under `cue api` to be an `eval` or `run` command, so the check, render and export commands go in the help guide. The guide should tell the reader to save the script to a file first. The existing evals passed with this script and a guide topic in place.
## Provenance

- evals 2026-12-30T01:10:54.105763137Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1669 failing=5 passing=1664
- audit 2026-12-30T01:11:34.768499195Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-30T01:15:36.965625537Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1669 failing=0 passing=1669

## Audit

No findings; checked CUE-302, CUE-303, CUE-304, CUE-305, CUE-306
