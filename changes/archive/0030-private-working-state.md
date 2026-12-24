---
module: cue
phase: applied
run: 20261222T143908-816e7221fe745eec3cef4957
---

## Motivation

A bulk edit must be able to read its staged effects without accidentally committing them.

## Interface

cue run [--apply --key KEY --reason TEXT] FILE|-. Begin with project.brief.update, project.scene(id).line(id).set_text, project.voice(id).direction and project.impact().summary().

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-076
During a run reads MUST see prior staged changes, including affected scenes and derived stale status, while project.base stays immutable. Preview returns an impact summary and discards staged changes. A collection iteration MUST preserve membership at iteration start.

### CUE-077
Require a nonblank key and reason for --apply. Direct apply MUST validate and atomically commit all permitted changes with actor, reason, prior and resulting revisions and a receipt. A read-only or no-op execution cannot advance content. A late error, changed base or lost authority MUST leave no partial update and identify the conflict.

### CUE-078
A retry using the same key, caller, project, script, imports and arguments MUST return the original successful receipt even after later changes. Reject different inputs under an existing key. A script MUST NOT elevate its mode or make a purchase.

## Modified

## Removed

## Decisions

- `Scene.line(id)` takes a bare dialogue cue ID and exposes `text` and `set_text(text)`. `Voice.direction` is readable and assignable on the working copy. `project.brief.update(title=...)` stages the working title and `project.brief.update(bible=...)` stages long-form Markdown using the document exchange rules. Policy changes require the existing producer choice command.
- Direct apply returns `mode: "apply"` and a `receipt` with `id`, `actor`, `reason`, `prior_revision`, `revision`, and `recorded_at` in integer Unix milliseconds. The CLI actor is `agent`. The host samples the receipt clock after staging and before acquiring the catalog write transaction. A successful run with no content changes returns a receipt with equal prior and resulting revisions.
- A changed base returns `STALE_RUN_BASE`. A current policy that requires the producer to choose the edit returns `RUN_AUTHORITY_REQUIRED`. When both checks fail, either diagnostic can identify the conflict.
- A changed script or reason under a successful key returns `RUN_KEY_CONFLICT`. The reason is an apply argument for retry identity. Failed runs leave the key available.
- Working and base brief handles expose `title` and `bible` for inspection. A title-only edit reports `title` in `changed_fields` as a project metadata change.
- Direct apply permits the supported edits under delegated and autonomous policy. Consultative policy permits receipts for runs with no net content changes.

## Notes

- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_07[6-8]_' -count=1` compiled and reached the public facade. CUE-076 reported the missing `Scene.line` method and rejected direction assignment. CUE-077 and CUE-078 returned `USAGE` before dispatching direct apply, so neither an attributed commit nor its historical retry receipt is available.
- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/... -skip 'Test_CUE_07[6-8]_' -count=1` passed the preceding module suite. `GOPROXY=off CGO_ENABLED=0 fireweed verify private-working-state` passed the evals phase with existing case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- The CUE-076 eval edits a line during active scene iteration and compares the stale filter before and after the edit. The script authoring change introduces scene creation and retirement, which can exercise actual membership changes during a loop. The CUE-078 retry eval varies program bytes, the apply reason, and the project. This slice exposes one CLI actor. The named-recipe slice supplies the public dependency and argument inputs for extending retry coverage.
- The existing disposable files under `packages/cue/internal/entry` can parse apply options, route receipts, and enforce result limits. `packages/cue/internal/hosted` can expose editable handles and immutable base reads, and `packages/cue/internal/project` can stage domain edits, reuse impact comparison, and commit against the live catalog with receipt and retry checks. The retained facade already builds and needs no stub.
- In implementation, `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/... -count=1` passed the full module suite. `GOPROXY=off CGO_ENABLED=0 fireweed verify private-working-state` passed the impl phase with the existing case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- Offline public CLI smoke checks covered fresh-catalog no-op receipts, title and voice persistence, four concurrent calls sharing one apply key, and replay of a paged apply result after a later revision.

## Audit

No findings; checked CUE-076, CUE-077, CUE-078
## Provenance

- evals 2026-12-22T14:46:29.257287Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=527 failing=23 passing=499
- audit 2026-12-22T14:47:06.339734Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T14:55:32.885069Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=527 failing=0 passing=523

