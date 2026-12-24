---
module: cue
phase: applied
run: 20261222T123149-b0dbe022b3cabf00cdf591ee
---

## Motivation

Hearing a finished scene never implied human approval of every component.

## Interface

cue status [SCENE], cue decide TARGET TOKEN approve|revise|note --reason TEXT --actor ACTOR, cue history [TARGET]. Initial targets script:ID, voice:ID, take:ID, scene:ID.

Have two reviewers read the same token. Approve once, then reject revision using the older token without appending an event. A fresh note advances the decision token while retaining approval. Repeat with unrelated targets.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### CUE-054
Expose independent revision tokens, blockers and pending, approved, revision-requested and stale states. An approval MUST bind only its target and current inputs. Reject approval of an incomplete or damaged target. Require upstream readiness for component scene approval. Bind each token to the target, current inputs and latest event for that target. Atomically reject an intervening decision or note even on unchanged content. Events elsewhere leave it valid.

### CUE-055
Persist actor, attribution source, target, token, action, rationale and chronology. A note MUST leave an earlier approval in force. A revision request MUST surface on resume. Distinguish an agent reporting a producer choice from authenticated human approval. Reject stale tokens, missing reasons and identity claims outside authority.

### CUE-056
A changed line MUST retire coverage of the affected script, dependent selection and scene without changing unaffected voice decisions or other scenes. Changing listening-only evidence may warrant review but MUST preserve matched audio. Prior versions and their decisions stay inspectable.

## Modified

## Removed

## Decisions

- Project and scene status expose an `approvals` array with `target`, `token`, `state`, and `blockers` for each target. Scene status includes the script, used voices, selected take targets including stale selections, and the scene itself. The revision-requested state is encoded as `revision_requested`.

- A scene needs current script, used voice, and required selected take approvals, with all required recordings usable. Listening reports can be recorded before or after approval.

- The CLI accepts `--actor agent` for the agent's own action and `--actor producer` to report the producer's choice. History records `attribution_source` as `agent` or `agent_reported` respectively. The CLI has no authenticated human identity input.

- `history [TARGET]` returns decision events in commit order in `decisions`, with the accepted token and the supplied rationale in `reason`. Decisions preserve the project content revision, and a stale token returns `STALE_DECISION_TOKEN` with the target in `error.subject`.

- Script and scene decisions expose the document version as `scene_revision`. Pass that value to `cue show scene:ID --at REV` to recover the document tied to the decision.

- Project status also lists alternate takes. Scene status lists selected takes, including a retained selection whose job was removed from the script.

- Scene approval checks the upstream verdicts when it commits. Upstream events leave the scene token valid while the scene's underlying inputs stay the same.

- Take approval covers the verified original and the script inputs for its recording job. A layered sound take follows its own cue when dialogue changes. A fresh decision can accept retained audio for the current inputs, and heard reports remain attached to their original audio.

- A voice decision covers its card, listening samples, and latest generation permission event. Changing listening samples can stale voice and scene approvals while preserving take approvals.

- Decision events report commit order in `position` and the supplied clock time in Unix milliseconds in `recorded_at`. `next` opens history for the earliest current revision request in active work.

## Notes

- The focused public-facade run compiled and failed all seven new evals. For CUE-054, status lacks decision tokens and help does not recognize `decide`. For CUE-055, project-wide `history` returns `USAGE` after successful playback and a heard report. For CUE-056, status lacks the approval entries needed to start the line-edit and listening-sample scenarios.

- The existing Go suite passed with CUE-054 through CUE-056 excluded. The boundary hook and `fireweed verify review-ledger` passed. Verification ran with CGO disabled and `GOPROXY=off`. Fireweed reported existing case-count warnings for CUE-005, CUE-013, and CUE-018.

- CUE-054 and CUE-055 can use implementation-writable `packages/cue/internal/entry/run.go` and `help.go` for dispatch, status, history, and resume, with a disposable ledger file beside `packages/cue/internal/project/catalog.go` for the transaction and event storage. CUE-056 can use the versioned documents and selection inputs in `scene_store.go`, `recording.go`, and `voice_samples.go`, with the existing media checks in `recording_check.go`. The public facade compiled without a stub.

- All seven review-ledger evals passed through the public facade. Full `fireweed verify review-ledger` passed with CGO disabled, `GOPROXY=off`, and temporary Go and playback caches. Fireweed reported the existing case-count warnings for CUE-005, CUE-013, and CUE-018.

- A layered CLI smoke test reused a scene token after upstream approvals and a note, rejected reuse after the scene decision, and checked that a line edit staled the dependent approvals while the isolated sound approval stayed current. The retained performance played after the edit, and status showed the stale sound selection after its cue was removed.
## Audit

No findings; checked CUE-054, CUE-055, CUE-056
## Provenance

- evals 2026-12-22T12:37:26.183022Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=340 failing=7 passing=330
- audit 2026-12-22T12:37:54.081506Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T12:47:12.118458Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=340 failing=0 passing=337

