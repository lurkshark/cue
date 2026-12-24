---
module: cue
phase: applied
run: 20261222T163637-aa579dbbe5f26db045e3bdf6
---

## Motivation

Three pauses need independent auditions and a later decision without re-executing the recipe.

## Interface

scene.candidate(label=...,edit=...,issue=...), candidate.listen(start,end), candidate.propose(), cue run --propose, cue proposals, cue show ID and cue listen ID.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-095
Capture the current staged inputs plus supplied edit without installing it. Each alternative MUST retain its own immutable operations, label, base, dependencies, renderer settings, impact and exact labeled stereo windows even if variables are later mutated. A separately labeled listen cannot substitute for its evidence.

### CUE-096
Only explicit --propose MUST durably save the nominated set atomically with IDs and expiry. Leave content unchanged. Preview nominations produce no actionable IDs. Reject empty sets, mixed modes, nomination during direct apply, missing evidence and any late failure without partial proposals. Require the same repair authorization for each nominated alternative as for direct application. Bind each affected decision and evidence window to that option.

### CUE-097
List and show MUST recover the whole comparison, source clocks, policy requirements and preview identity in a fresh process. listen MUST reproduce the stored preview with ordered stereo parts and no rerun. Preserve siblings for comparison and report stale or expired applicability separately.

## Modified

## Removed

## Decisions

- A saved run returns ordered `candidates`, and `cue proposals` returns the saved summaries under `proposals`. Each summary exposes `id`, `label`, `base` as the captured content revision, `preview_digest` as the frozen mix digest, ordered `previews` as evidence IDs, `expires_at` in Unix milliseconds, and `applicability` as `applicable`, `stale`, or `expired`.
- `cue show ID` expands the summary with sibling IDs in `siblings`, frozen `operations` and `impact`, the original take identity and clock in `source`, and format settings in `renderer`. It reports the captured `policy` and option-specific `repairs` using the issue ID, version, original audio ref, digest, range and recorded resolution.
- Private candidate listens use the run's ordinary labeled `audio` handles. Saved details expose ordered `windows` with the preview IDs, digest, labels and half-open bounds in the renderer's frame clock, and `cue listen ID` starts at the first saved window and continues through each in call order.
- A saved option expires after one hour. Expired and stale options remain inspectable and playable from their retained audio. A changed content base or linked issue version, unavailable source or prior edit, or new unresolved issue on the captured audio inputs marks the option stale before expiry.
- Repeated nominations of the same candidate retain its first position. Proposal playback numbers stereo parts across the saved windows, starts a new part at each window boundary, and accepts `--out` to save the selected part.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_09[567]_' -count=1` compiled and exercised all four new evals through the retained facade using synthetic PCM and offline transports. CUE-095 failed on the missing `Scene.candidate` method. CUE-096 and CUE-097 failed on the missing `--propose` mode and proposal commands. Every assigned ID has runtime fail-first evidence.
- The evals compare exact stereo frames, including multipart playback of disjoint windows, after deleting the recipe and reopening with a fresh audition cache. They cover late failure, a same-label standalone listen of identical audio, separate authorizations for sibling options, a shifted issue requiring both decisions, and stale and expired applicability.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify frozen-alternatives` passed the evals phase with existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060. `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./... -skip '^Test_CUE_09[567]_'` passed the existing suite.
- The retained facade already builds. CUE-095 can use the implementation-writable `packages/cue/internal/hosted/` bindings and `packages/cue/internal/project/working_copy.go` and `performance_edit.go` for immutable capture. CUE-096 can extend `packages/cue/internal/entry/hosted.go` and use the catalog transaction and repair validation in `packages/cue/internal/project/run_commit.go` and `repair.go`. CUE-097 can add proposal reads under `packages/cue/internal/project/` and route them through the existing entry dispatch and stereo listening bridge. The existing command boundary provides fail-first diagnostics without a stub.
- Implementation verification passed for all four CUE-095–097 evals, including exact stereo replay across multipart and disjoint windows with the recipe removed and a fresh cache. `CGO_ENABLED=0 GOPROXY=off fireweed verify frozen-alternatives` passed the impl phase with the same four B02 warnings. `CGO_ENABLED=0 GOPROXY=off go test -count=1 ./...` passed the full suite.
## Audit

No findings; checked CUE-095, CUE-096, CUE-097
## Provenance

- evals 2026-12-22T16:43:57.723742Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=641 failing=9 passing=630
- audit 2026-12-22T16:44:30.288519Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T16:54:05.808851Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=641 failing=0 passing=639

