---
audit_rounds: 2
module: cue
phase: applied
run: 20270101T142211-9de14552629ff04b069af102
---

## Motivation

A fresh agent has only the executable. Help has to teach the whole path from a story to a delivery, with scripts that run.

## Interface

`cue help` gains the topics `adapt`, `cast`, `pronounce`, `record`, `review`, `repair`, `mix`, `layers`, `assemble`, `deliver`, `money`, `policy` and `automate`.

## Added

### CUE-644
`cue help adapt` MUST take a director from fidelity, length, voices, recurring sounds and pronunciation to a scene that works for the ear. It shows one visual action turned into sound.

### CUE-645
`cue help record` MUST explain what the project's strategy needs in a script: timing, effects, acting notes and what isn't allowed, with one correct and one corrected example. Help text never reaches a model.

### CUE-646
Each topic MUST name what comes before and after it and have at least one script or command that runs. Together they lead from a story to a delivery without any other source.

### CUE-647
Every example in help MUST run as printed on the synthetic project that the page describes, without a key, a grant or a network. An example that needs one of these says so next to it, and runs as printed once it is there.

### CUE-648
`cue help assemble` MUST have one script that repairs a join, changes a scene's level, places a sound twice, once across a scene change, adds a closing sound and sets delivery settings. It then shows the commands that apply, check, render and export.

### CUE-649
`cue help review` MUST say to report only what was played and heard, that a check, a render or an export isn't listening, and how to withdraw a wrong report.

### CUE-650
`cue help policy` MUST explain the four separate questions: who chooses a remedy, whether an edit can be applied, what may be spent and who accepted the result. It says what a script can never do.

## Modified

## Removed

## Decisions

- Workflow pages link adjacent help topics through `previous` and `next` lists. Each `examples` entry gives the command as an `args` list after `cue`. An entry with `bind` names values from its JSON output using dot-separated fields and zero-based indexes. A later `${name}` argument slot takes that value. Starlark source is passed as a literal argument.
- The offline walkthrough starts in an empty synthetic project with optional local WAV inputs described where they are used. Layered examples can name the separate synthetic project `layered` in their `project` field. The examples use local operations, and the paid route explains the prerequisites for proceeding.
- The adaptation shows a gate or door opening and uses the sound of its hinge to convey the action. The page's `adaptation.visual_action` and `adaptation.sound` quote the action in the example story and the audible cue in the resulting scene script.
- The corrected recording example demonstrates the integrated strategy's rule that foreground cue start times follow script order. Its `correction.before` and `correction.after` show the violating and corrected source excerpts next to the runnable corrected command.
- Paid examples use the separate synthetic project `paid`. Its optional OpenRouter submission lists the key, an order-specific spending grant and provider network access next to the command in `requires`, an array of prerequisite descriptions.

## Notes

Update README.md for the new interface as a direct commit after the queue is finished. It is protected from workers.

The focused test command `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(64[4-9]|650)_' -count=1` failed first for all seven IDs on existing help behavior. The old `deliver` page lacks links and runnable examples, `review` is only a namespace index, and several topics are absent or resolve to search results.

The assembly fixture was exercised independently with the existing public commands. Two 400 ms recordings, the 80 ms starting gap, a 120 ms bell and an 80 ms closing sound support clearing the join, adding a 40 ms overlap and spanning the boundary with the bell. The scene gain envelope and explicit delivery gain and peak settings apply, check, render and export with no provider keys or traffic. The implementation can extend `packages/cue/internal/command/help.go` and add disposable workflow content under `packages/cue/internal/command/`.

The existing CUE-018, CUE-383, CUE-399, CUE-402 and CUE-404 help evals passed in a focused run alongside the unchanged command probes.

After the audit corrections, the focused test command still failed first for all seven IDs against the pre-implementation baseline. An independent local probe exercised the foreground-order violation and correction through `production.plan`, the exact `cue submit ORDER` command with the key and grant supplied individually and together, and a partial scene gain envelope. The paid probe returned a synthetic WAV through an injected recording transport and verified the retained take. The active sample amplitude check distinguishes the gain envelope from cutting or inserting silence in these steady-level fixture clips.

After recovery, the focused test command failed first for all seven IDs on the same baseline with both provider keys unset. An offline CLI probe used a synthetic voice reference and `production.compile` to verify that an out-of-order foreground cue blocks the request and that correcting the cue order yields a ready request with a prompt and digest. The probe also verified that an unrelated script leaves the existing request unchanged and that reporting the compiled request exposes its public summary.

The implementation adds the linked workflow pages to the help index and retains the `review` namespace operations on its workflow page. With `OPENROUTER_API_KEY` and `FAL_KEY` unset, `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(018|383|399|402|404|64[4-9]|650)_' -count=1` passed. The walkthrough applied, checked, rendered, published and exported the synthetic project locally. The optional paid example used the eval's injected OpenRouter transport, which returned a synthetic WAV without network access.

## Provenance

- evals 2027-01-01T14:36:57.643540214Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1080 failing=20 passing=1060
- audit 2027-01-01T14:37:47.342353608Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T14:51:02.30209928Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1080 failing=20 passing=1060
- audit 2027-01-01T14:51:43.984352374Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T15:08:45.436849341Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1080 failing=20 passing=1060
- audit 2027-01-01T15:09:13.438496415Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T15:21:21.03603322Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1093 failing=0 passing=1093

## Audit

No findings; checked CUE-644, CUE-645, CUE-646, CUE-647, CUE-648, CUE-649, CUE-650
## Recovery

- Recovered evals from attempt 1 (dfe3690cc1f29d846eb81a159e0a38f96aba0584).
  Blocked reason: evals hosted attempt allowance exhausted
  Rationale: Require the standalone correct example to produce a strategy-valid request, as well as testing the corrected example under CUE-645.

