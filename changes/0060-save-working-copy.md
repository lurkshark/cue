---
audit_rounds: 2
blocked: audit round limit reached
module: cue
phase: audit
run: 20261223T001208-b7e765831abc10099d0998b5
---

## Motivation

Conflicting creative requests call for independent alternatives with shared immutable media.

## Interface

cue run --save NAME FILE, cue show revision:NAME. Produce a separately discoverable local project usable by the same CLI.

Save twice with three pending alternatives, a prior direct edit and a pinned recipe. In the grandchild, replay identical evidence and apply one local option. Confirm the parent and first child retain all choices, active edits and decisions. Repeat with a staged change that invalidates an option and with tampered evidence.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### CUE-148
Explicit save MUST create a named copy with staged local content, frozen provenance and reusable audio while preserving its parent. A new process MUST discover the copy as its own project. Further edits, choices, hearing notes and approvals in either copy cannot alter the other. No inherited live grant or duplicated spendable balance.

### CUE-149
Reject existing names, invalid paths, conflicting modes and failed or canceled recipes without publishing partial copies. Reading immutable data from the copy MUST remain possible when working independently of parent state. Exclude unreferenced temporary previews, credentials and disposable caches. Saving a staged correction requires the same authority as applying it.

### CUE-150
A saved copy MUST preserve decisions, approvals, hearing notes, issue history, verified cited audio, retained direct auditions and pinned recipe versions. Validate referenced evidence before exposing the copy. Corrupt or missing evidence fails the save with the affected reference. Staged edits invalidate only the dependent reviews in the child. Exclude unrelated scratch material.

### CUE-151
Copy pending comparisons with their complete frozen evidence. Applicable choices MUST receive child-local identities bound to the same inputs, authority requirements and original expiry. Remap local references without accepting parent IDs. Show invalidated choices as stale. Neither saving nor applying in the child changes parent selection or proposal state.

## Modified

## Removed

## Decisions

- `cue show revision:NAME` reports the saved project's absolute root in `path`, which a caller can use as its working directory or pass to `--project`.
- A retained direct audition can be replayed in the saved project through its original `audio:` reference during the original lifetime.

## Notes

- The public-boundary evals use synthetic PCM, an injected clock and HTTP transport, and fresh subprocesses. They exercise a two-generation save with three pending options and two windows per option. They replay the frozen stereo windows, apply a child-local choice, and check both ancestors' edits, approvals, issue history, and pending options. Separate cases cover independent post-save commits, direct audition replay after withholding the parent cache and rejection at the original expiration, staged review invalidation, missing and tampered evidence, and rejected saves.
- The CUE-148 spending audit remains open. The retained CLI cannot create or inspect a live grant or a nonzero balance in this phase. Change 0076 adds `budget` and `grant` and repeats the saved-copy requirement. Its public eval can compare the parent's available balance before and after saving and confirm the child starts at zero. Change 0077 adds `submit`, which can test that a live parent grant cannot fund an otherwise eligible child quote and that the injected transport receives no request. The current credential exclusion check covers local file retention under CUE-149.
- In the post-audit rerun, `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(148|149|150|151)_' -count=1` built and produced the expected fail-first results for all four IDs. All seven top-level tests reached the save command. The current parser returns `USAGE` for `--save` before staged execution, repair authorization, or evidence validation can run.
- The post-audit rerun of `CGO_ENABLED=0 GOPROXY=off fireweed verify save-working-copy` passed the evals phase with existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The retained facade builds without a stub. Save parsing and execution can extend `packages/cue/internal/entry/hosted.go`, and revision lookup can extend `packages/cue/internal/entry/run.go`. The save transaction, frozen evidence and remapping belong in writable files under `packages/cue/internal/project`, alongside the catalog, run commit, proposal, recipe and media stores. Direct audition retention can use `packages/cue/internal/entry/hosted_audio.go`.
- The evals now compare each ancestor's public state before saving and after the grandchild applies a choice. Both generations reject ancestor option IDs, and the grandchild must replay the original direct audition with both ancestor caches withheld. The saved audition remains inspectable one millisecond before its original expiration.
- After these updates, the targeted offline test command again built and all seven top-level tests reached `run --save` and failed at the unsupported flag, covering the four assigned IDs. `CGO_ENABLED=0 GOPROXY=off fireweed verify save-working-copy` passed the evals phase with the same five B02 warnings.

## Audit

- CUE-148: "No inherited live grant or duplicated spendable balance." - No assertion checks that the saved copy cannot use the parent's live grant or that saving leaves the combined spendable balance of both projects at or below the parent's pre-save balance.
## Provenance

- evals 2026-12-23T00:22:04.52067Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=998 failing=11 passing=987
- audit 2026-12-23T00:22:34.890146Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-23T00:27:12.709002Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=998 failing=11 passing=987
- audit 2026-12-23T00:27:40.996201Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-23T00:32:39.980194Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=998 failing=11 passing=987
- audit 2026-12-23T00:33:07.521498Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0

## Questions

- CUE-148: "No inherited live grant or duplicated spendable balance." - No assertion checks that the saved copy cannot use the parent's live grant or that saving leaves the combined spendable balance of both projects at or below the parent's pre-save balance.

