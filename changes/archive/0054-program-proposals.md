---
audit_rounds: 1
module: cue
phase: applied
run: 20261222T220353-7ffa8df6d1ef9761609ab5fb
---

## Motivation

An offline handoff should preserve the exact multi-scene option a director heard.

## Interface

project.candidate(label=...), candidate.listen(...), candidate.propose(), cue run --propose, cue show, listen and apply. Use distinct windows across multiple scenes.

Use two scenes with independent defects. Try direct application and nomination with one link missing. Try stale evidence and a policy change before applying a saved choice. With valid choices, move both windows, commit, restart and verify just one repair. Check that the other remains pending with its own playable range. Allow an unrelated edit.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-135
Freeze complete staged programs, placements, gaps, scene edits, named issue links and input pins. A comparison MUST preserve sibling independence and list changed scenes, impacted decisions and windows in explicit clocks. Require a current link and covering window for every affected repair. Reject omitted links, missing evidence or mismatched issue scope before saving any option.

### CUE-136
Restore exact stereo preview parts after restart without recomputation from mutable files. Apply exactly one complete program atomically through the existing conflict and retry rules. Compare every selected window with its final frames. Verification MUST reject a wrong chapter, unrelated window or stale render. Map each pending check to its own resulting range and issue version. Verifying one MUST leave the others pending across restarts.

## Modified

## Removed

## Decisions

- A program candidate uses `candidate.listen(start, end)` with half-open milliseconds on the frozen program clock. Proposal details expose the frozen assembly edit in `operations.program` and identify the 48 kHz window coordinates with `clock: "program"`.
- A pending program repair uses the committed program playback reference and its mapped 48 kHz program range in `next.verification_window`, with `clock: "program"`. The existing verification command takes milliseconds on that same clock for the referenced result.

## Notes

- The offline public-boundary fixture uses two independent issues, distinct stereo takes, and two options with different scene edits, chapter gaps, and anchored placements. Each option has a window long enough to split into stereo parts, followed by a separate window in the second chapter.
- A focused CGO-disabled run passed the direct-apply control. It rejected an omitted closing link, permitted a same-length edit outside both disputed ranges, and reproduced the independently calculated program digest after direct apply with both links. The first full focused run compiled and reproduced fail-first behavior for CUE-135 and CUE-136 with a located `SCRIPT_FAILED` diagnostic for the absent `project.candidate` method.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify program-proposals` passed the evals phase and accepted fail-first evidence for both assigned IDs. It reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The implementation-writable paths for candidate capture and registration are `packages/cue/internal/hosted/candidate.go`, `program.go`, and `registry.go`. The capture, repair mapping, proposal store, and apply paths are under `packages/cue/internal/project/` in `candidate.go`, `program_repair.go`, `proposals.go`, `proposal_apply.go`, `repair.go`, and `issue_verification.go`. The public command routing and handoff are under `packages/cue/internal/entry/` in `proposals.go` and `issues.go`. The retained command facade already enables fail-first evidence without a stub.
- The CUE-135 audit case nominates a program with both mapped repair windows, a current opening link, and the closing issue version superseded by its recorded edit decision. It requires `STALE_ISSUE_VERSION` for the closing issue, an empty proposal listing, and unchanged program and issue state.
- The focused offline run compiled and passed the direct-apply control. The new case reached `project.candidate` at line 14 and returned `SCRIPT_FAILED` because the method is absent. `CGO_ENABLED=0 GOPROXY=off fireweed verify program-proposals` passed the evals phase with the same five B02 case-count warnings.

- The implementation passed the focused offline CUE-135 and CUE-136 evals and the neighboring proposal, layered mix, and assembly regression tests. The public handoff replayed the saved stereo parts with an empty audition cache, rejected stale evidence and policy, matched the selected program's final PCM, and kept the second mapped check pending after verifying the first.
- Additional offline command-line checks compared and applied alternatives with staged chapter-local placements and staged layered mixes. In both cases the committed program render matched the selected preview digest. Program renders now reuse retained WAV bytes for byte-identical chapter artifacts.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify program-proposals` passed the implementation phase with the existing five B02 case-count warnings.

## Audit

No findings; checked CUE-135, CUE-136
## Provenance

- evals 2026-12-22T22:11:42.292185Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=900 failing=8 passing=892
- audit 2026-12-22T22:12:22.783593Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T22:15:43.580987Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=901 failing=9 passing=892
- audit 2026-12-22T22:16:08.269819Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T22:27:12.823337Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=904 failing=0 passing=904

