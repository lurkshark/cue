---
audit_rounds: 1
module: cue
phase: applied
run: 20261223T042702-e2097f520e264f7bda8715c4
---

## Motivation

Once references exist the agent must separate fresh work, reused takes and optional tests.

## Interface

cue estimate SCENE, cue show QUOTE, production.quote(request). Host-issued clock through RunWith.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### CUE-177
Cue MUST return per-job model, provider, duration or bytes, references, fingerprint, estimate, proposed reserve and action. Freeze a retrievable expiring quote for eligible committed requests. Group exact duplicates and exclude reuse, duplicates and unresolved jobs from new spend. Distinguish zero cost, unknown cost and blocked work.

### CUE-178
Recheck current committed request and attachment inputs on quote inspection. A stale, expired or preview-only quote MUST explain how to refresh and cannot be submitted. A staged hosted quote MUST reveal impact without making a purchase or granting authority.

## Modified

## Removed

## Decisions

- Scene estimates list performance and configured sound jobs in cue order. `action` uses `record` for fresh work, `reuse` with `request_take` for a verified match, `duplicate` for repeated fingerprints, `blocked` for unresolved inputs, and `unpriced` for a compiled request whose historical price cannot be represented. Use `reason` on blocked and unpriced rows.
- Keep the historical `basis`, `estimate_micros`, and `reserve_micros` on priced rows, including matches and duplicates. The estimate's `new_estimate_micros` and `new_reserve_micros` sum only fresh priced work, including an explicit zero when no such work exists. An unpriceable amount is null or omitted and an unrepresentable price cannot produce a purchase quote.
- Group duplicates by exact request digest in an estimate. The first occurrence owns any new quote, later duplicates may refer to that same quote, and a verified match from any scene needs no new quote.
- `show QUOTE` returns the frozen job summary at the top level with the original `quote` and `expires_at` in Unix milliseconds. Use `applicability` values `applicable`, `stale`, and `expired`, and return scene estimate `next_args` on stale or expired quotes. A quote expires when the supplied clock reaches its deadline, and an unrelated listening-only change does not stale matching inputs.
- The hosted `production.quote(request).summary()` uses the same job summary. A quote for staged request inputs reports `applicability: "preview_only"` with guidance to commit and refresh, has no submission ID, and exposes the usual run impact in the receipt.
- Recording quote IDs are scoped to their issuing project and expire one hour after issuance on the host clock.
- A draft scene estimate lists its configured jobs as blocked until the scene is ready. It includes any historical pricing that can already be calculated.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(177|178)_' -count=1 -v` built successfully. The five CLI cases reached `cue estimate SCENE` and returned `USAGE`. The hosted case reached `production.quote` and returned `SCRIPT_FAILED` at line 2 because the method does not exist yet.
- The evals use synthetic WAVs and receipts, a host-issued clock, and an offline transport. The quote reopen case uses a fresh process with a different project in its caller directory.
- CLI estimate and inspection can use a disposable command beside `internal/entry/script_forecast.go`, routed by `internal/entry/run.go`. `internal/project/compile_scene.go`, `script_forecast.go`, `request_reuse.go`, `generation_reference.go`, and `catalog.go` are writable for compiled identity, price, reuse, permitted attachments, and durable quote state. `internal/hosted/production.go`, `registry.go`, and `internal/entry/hosted.go` are writable for hosted quote summaries and persistence. The retained `packages/cue/api.go` boundary already supplies the clock and transport, so no stub is needed.
- A temporary public-facade fixture check independently confirmed both Seed prices, the staged before-and-after request digests in impact, and equality of the staged digest with the subsequently committed request.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify recording-quotes` passed the evals phase with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The CUE-178 audit follow-up checks that hosted production and both quote values expose no grant or submission operation. The submission cases use funded projects, fake credentials, and an offline transport. They attempt to submit the retained stale and expired IDs with an explicitly issued grant that remains live through the quote deadline, and check the budget and job receipts after rejection. The funded hosted case checks that preview leaves those receipts intact and that submission of the committed quote returned by the run requires a separate grant.
- The submission cases use the existing public command availability check shared with the saved-copy spend evals. They exercise rejection once `cue submit` lands in `0077-openrouter-submit`. Dispatch to an unknown command does not count as a rejection.
- The focused offline Go test command above rebuilt successfully after the audit follow-up. Five CLI cases failed at the missing `estimate` command with `USAGE`, and the hosted case failed at the missing `production.quote` method on line 2. The submission case reported an explicit skip because `cue submit` is unavailable. Offline Fireweed verification passed again with the same existing B02 warnings.
- Implementation verification passed with `CGO_ENABLED=0 GOPROXY=off fireweed verify recording-quotes`. Fireweed reported only the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(17[1-8]|018|077|078)_' -count=1 -v` passed. The two submission checks skipped because `cue submit` is unavailable in this phase. A temporary public-facade check also passed for apply receipt retry and project-local quote lookup in a saved copy.

## Audit

No findings; checked CUE-177, CUE-178
## Provenance

- evals 2026-12-23T04:36:49.897043Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1131 failing=6 passing=1123
- audit 2026-12-23T04:37:29.812325Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-23T04:45:27.464029Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1132 failing=6 passing=1123
- audit 2026-12-23T04:45:54.852479Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T04:56:25.362399Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1133 failing=0 passing=1129

