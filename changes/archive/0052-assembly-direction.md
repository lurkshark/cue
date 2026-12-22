---
module: cue
phase: applied
run: 20261222T211243-62d2306992f6746e598fd059
---

## Motivation

A transition and its music belong to the program rather than to a voice performance.

## Interface

project.program.edit(), project.program.set_edit(edit) and program.render(). Edit includes order, gap_ms, scene overrides, transition overlaps and program placements.

Remove a middle chapter with an existing transition and a sound anchored to it. Require an explicit repair of the invalid anchor. Restore the chapter and check that an unrelated chapter still uses the same recording.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-130
Expose an independent editable value of the active program. Reorder chapters once each, override gaps, apply bounded stereo overlaps and place a sound at an absolute program time or relative to a chapter. Preserve chapter-local placements. A gap and overlap at one join MUST conflict. Include overlap and tail extents in the manifest.

### CUE-131
Require dry pins for timed overrides. Include each active scene exactly once. Reject retired, duplicate or omitted chapters, stale bindings and impossible transitions. Flag overrides orphaned by retirement and offer remapping. Committed changes MUST invalidate only dependent assembly reviews. Unrelated recording and scene selections MUST survive. Resolve program anchors after gap changes. Direct assembly changes MUST check all affected repairs, including timing moves across chapters, before committing.

## Modified

## Removed

## Decisions

- `Program.edit()` returns an independently mutable dictionary with `order`, `gap_ms`, `gap_before_ms`, `dry_pins`, `transitions`, and `placements`. With no saved edit, start from the active roster with zero default gap and empty overrides. `set_edit(edit)` snapshots the value, and hosted render and CLI program commands without an explicit plan use the staged or committed edit.
- A transition gives bare scene IDs in `from` and `to` and a positive `overlap_ms` on their shared boundary. It takes the place of the default gap, conflicts with a positive explicit gap before the incoming chapter, and uses the existing equal-power stereo overlap.
- A placement gives `id`, `sound_id`, and either `at_ms` on the program clock or `chapter` with `offset_ms` measured from the resolved chapter start. It reuses scene placement treatment settings. In the manifest, transitions use scene references and half-open `start_frame` and `end_frame`. Program placements use `start_frame`, `direct_end_frame`, and `end_frame` on the 48 kHz program clock. Chapter `rendered_digest` still identifies the scene mix, while exported chapter WAVs contain the corresponding program-master frames.
- `dry_pins` maps bare scene IDs to the current chapter `dry_digest`. Pin a per-chapter gap's incoming scene, both transition endpoints, and the chapter of a relative placement. Invalid roster entries, missing or stale pins, and invalid joins use `INVALID_PROGRAM_PLAN` with the affected chapter as subject.
- Retirement leaves saved timed overrides visible for explicit removal or remapping. `project.impact().summary()` reports them in `unresolved_program_overrides` with the retired `scene` and `reason` plus either the `placement` ID or transition `from` and `to` scene references. Rendering with orphaned overrides returns `UNRESOLVED_PROGRAM_OVERRIDE` with corrective guidance.
- `cue show program` adds a `stale` flag to the saved render based on its assembly inputs. A render stays exportable after its inputs change. Direct assembly changes use the existing `project.link_repair(id, version)` diagnostics and validate moved issue intervals against the old and new chapter clocks.

- The active order preserves the saved relative order of surviving chapters. A restored chapter resumes its saved position when the edit still includes that position, and newly active chapters without a saved position follow in source order.

## Notes

- CUE-130 and CUE-131 are exercised through the retained `cue.RunWith` boundary. The fixtures use generated stereo PCM and a transport that rejects HTTP requests.
- `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(128|129|130|131)_' -count=1 -v` compiled and ran. All five CUE-128 and CUE-129 evals passed. The new evals for both assigned IDs reached the hosted command after fixture setup and failed with `SCRIPT_FAILED` because `Program.edit()` is absent.
- `CGO_ENABLED=0 fireweed verify assembly-direction` passed the evals phase and accepted fail-first evidence for both IDs. It reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- Both IDs can be implemented in `packages/cue/internal/hosted/program.go`, `packages/cue/internal/hosted/registry.go`, and the assembly, impact, repair, and working-state files under `packages/cue/internal/project/`. CLI diagnostics can extend `packages/cue/internal/entry/`, and sample processing can reuse `packages/cue/internal/media/`. The retained facade builds without a stub.
- Implementation verification passed with `CGO_ENABLED=0 fireweed verify assembly-direction`. Fireweed reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The focused CUE-128 through CUE-131 evals passed through `cue.RunWith` with generated stereo PCM and offline fixtures. They exercised preview and CLI sample agreement, exact chapter exports, reflection tails, pin and roster rejection, retirement and remapping, component review preservation, and repair authorization across moved chapters.
- An offline temporary Go test overlay exercised a layered program with 180 seconds of leading silence, a stereo transition, and a chapter-relative placement extending the master. Check and render agreed on the WAV digest and extent.

## Audit

No findings; checked CUE-130, CUE-131
## Provenance

- evals 2026-12-22T21:21:58.924453Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=874 failing=14 passing=860
- audit 2026-12-22T21:22:54.304672Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T21:37:18.011914Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=874 failing=0 passing=874

