---
audit_rounds: 2
module: cue
phase: applied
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
- For change 0076, `cue budget` exposes `limit_micros`, `available_micros`, and `held_micros` as top-level integer USD micros, including explicit zeroes. `cue grant` exposes the issued grant in top-level `id`.
- For change 0071, `cue estimate SCENE` exposes per-job quote information in `jobs`. Eligible rows include the submit-ready ID in `quote`, the compiled fingerprint in `request_digest`, the route in `provider` (such as `openrouter`), and the suggested hold in integer USD micros in `reserve_micros`.
- For change 0077, passing a grant from another project to `cue submit` returns `GRANT_NOT_FOUND` with the supplied grant ID in `error.subject`.

- A named copy lives at `revisions/NAME` beneath its parent. Names use the catalog ID format, and the copy has its own project marker and catalog.
- Save copies verified retained media byte-for-byte into the child. A save without content edits preserves the captured content revision, and the child has a new project ID in every save.

## Notes

- The public-boundary evals use synthetic PCM, an injected clock and HTTP transport, and fresh subprocesses. They exercise a two-generation save with three pending options and two windows per option. They replay the frozen stereo windows, apply a child-local choice, and check both ancestors' edits, approvals, issue history, and pending options. Separate cases cover independent post-save commits, direct audition replay after withholding the parent cache and rejection at the original expiration, staged review invalidation, missing and tampered evidence, and rejected saves.
- The CUE-148 balance eval activates with change 0076 and checks the funded parent's balance before and after saving and the child's initial zero limit, available balance, and holds. The grant eval activates with change 0077. It issues a live grant before saving, separately funds the child, and estimates the same committed request in the child. Submitting that fresh quote with the parent grant must return the grant diagnostic with zero intercepted HTTP calls, unchanged balances and no new holds or jobs. Issuing a child-local grant for the same quote confirms eligibility. Both gates require an unknown help topic and unknown command dispatch to skip.
- In the post-audit rerun, `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(148|149|150|151)_' -count=1` built and produced the expected fail-first results for all four IDs. All seven top-level tests reached the save command. The current parser returns `USAGE` for `--save` before staged execution, repair authorization, or evidence validation can run.
- The post-audit rerun of `CGO_ENABLED=0 GOPROXY=off fireweed verify save-working-copy` passed the evals phase with existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- With the deferred spending evals added, `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(148|149|150|151)_' -count=1 -v` compiled and reproduced the seven expected save failures across all four IDs. It skipped the two new evals after confirming that `budget` and `submit` are still absent from the public CLI.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify save-working-copy` passed with the new spending evals and the restored saved-evidence assertions. The same five B02 warnings remained.
- The retained facade builds without a stub. Save parsing and execution can extend `packages/cue/internal/entry/hosted.go`, and revision lookup can extend `packages/cue/internal/entry/run.go`. The save transaction, frozen evidence and remapping belong in writable files under `packages/cue/internal/project`, alongside the catalog, run commit, proposal, recipe and media stores. Direct audition retention can use `packages/cue/internal/entry/hosted_audio.go`.
- The post-save child clock advances by one minute. The receipt check now requires the exact invocation time of each fixture, retaining the fixed time for the original working-state cases.
- The implementation creates a private catalog snapshot, verifies retained bytes, remaps comparison and delivery identities, and checks authority before publishing the child marker. A CLI smoke test confirmed independent post-save commits. Restored the implementation after re-auditing the corrected CUE-148 cases.

## Audit

No findings; checked CUE-148, CUE-149, CUE-150, CUE-151
## Provenance

- evals 2026-12-23T00:22:04.52067Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=998 failing=11 passing=987
- audit 2026-12-23T00:22:34.890146Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-23T00:27:12.709002Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=998 failing=11 passing=987
- audit 2026-12-23T00:27:40.996201Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-23T00:56:02.65273Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1000 failing=11 passing=987
- audit 2026-12-23T00:56:33.22006Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T00:57:50.877984Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1001 failing=0 passing=999

