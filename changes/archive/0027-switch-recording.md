---
audit_rounds: 1
module: cue
phase: applied
run: 20261222T134728-545ebd8671e69ff7907ab679
---

## Motivation

An editor must be able to hear a replacement in context and return to the first performance without repurchasing.

## Interface

cue takes SCENE --select TAKE --base REV --reason TEXT, --restore NAME --from CURRENT_NAME, cue status SCENE.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### CUE-068
Cue MUST select a verified take for its own scene and job only, preserving every previous take and recording the reason. Reject stale base, mismatched script or job and incompatible active edits. Recompute current listening state, impacted reviews and next action on reopen.

### CUE-069
Before integrated finishing, restore MUST switch the entire saved scene and verified raw selection together between named scripts. Check the current script and selection match --from, and destination recording and attached dependencies still match. Reject missing scripts, conflicting edits or mismatched inputs without altering either name. Switching back reuses audio.

## Modified

## Removed

## Decisions

- `--select` accepts a retained `take:ID`. The take identifies its job, including an isolated sound job in a layered scene. A selection change advances the project content revision and its reason is readable in `cue history scene:ID`.
- Use `STALE_SCENE_BASE` for a stale selection base, `STALE_AUDIO_SOURCE` for an unavailable retained recording, and `PERFORMANCE_NOT_FOUND` for an unknown restore name. Identify the scene, take, or name respectively in `error.subject`.
- A named restore reactivates the original scene document revision under a new project content revision so evidence tied to that document can apply again. A switch that already matches the live document and take reuses the current project revision.
- A layered sound take can follow its unchanged source and cue across script revisions. Restoring a named performance requires each attached sound take to match a job in the destination scene and pass original audio verification.

## Notes

- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_06[89]_' -count=1` compiled and reached the public CLI. CUE-068 selection of a matching take and CUE-069 restore requests with mismatching or missing named inputs failed because the CLI returned `USAGE` for both switch forms.
- The active-edit eval uses the public edit workflow once Cue advertises edited review. That dependency is a later change. The current evals exercise conflicting script and selection inputs through document and take imports.
- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/... -skip 'Test_CUE_06[89]_' -count=1` passed the preceding module evals. `GOPROXY=off CGO_ENABLED=0 fireweed verify switch-recording` passed eval-phase verification with existing case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- Implementation can use the disposable CLI files `packages/cue/internal/entry/takes.go` and `help.go` for both forms. The disposable project files `performances.go`, `recording.go`, and `scene_store.go` hold named takes, raw selections, and historical scene documents. `scene_status.go`, `approval.go`, and `entry/run.go` supply the reopened review and resume views. New files under either internal package are writable.
- The audit follow-up adds a CUE-069 eval that removes the destination's historical script body from a temporary catalog while preserving both names and their audio. It checks rejection, unchanged scene and catalog state, and successful restoration after the script is recovered. The switching coverage eval now reads observations directly because the fixture already has a valid producer approval in take history.
- The repeated offline fail-first run reported 17 failures and one skip among the selected cases and subtests. The new missing-script case reached the public `--select` prerequisite, which currently returns `USAGE`. The existing restore rejection cases reached `--restore` and also returned `USAGE`. The preceding module evals passed offline.
- Offline `fireweed verify switch-recording` passed again in the eval phase with the same case-count warnings.
- The targeted switching evals and offline `fireweed verify switch-recording` passed in the implementation phase. The same four case-count warnings remain. The active-edit eval skipped because committed edits are introduced by stage-performance. Its commit path will need to supply the active edit state to the switching checks.
- An offline CLI smoke test reopened a catalog using the earlier scene view, restored a named script, reused its transcript alignment, and confirmed that a new take imported against the restored document. It also checked that resume follows the replacement after switching away from a take with a revision request.
## Provenance

- evals 2026-12-22T13:53:21.288098Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=446 failing=16 passing=425
- audit 2026-12-22T13:54:45.366736Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T13:58:10.023288Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=447 failing=17 passing=425
- audit 2026-12-22T13:58:59.519703Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T14:05:49.548621Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=447 failing=0 passing=442

## Audit

No findings; checked CUE-068, CUE-069
