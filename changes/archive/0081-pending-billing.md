---
module: cue
phase: applied
run: 20261223T082921-33bdcac013cc6a46b84df485
---

## Motivation

Fresh agents must settle several delayed costs without waiting indefinitely or replaying purchases.

## Interface

cue sync-cost --pending [--wait SECONDS], cue next, project.budget(), project.jobs().

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### CUE-200
Cue MUST attempt each unsettled OpenRouter remote ID, persist successes immediately and report skipped and outstanding jobs. Zero wait means one pass. Retry only billing GETs for delayed metadata, 404, 429 and transient server errors within one shared bounded deadline. A settled retry performs no request.

### CUE-201
Report holds, charges, overruns and actionable recovery from the same ledger in hosted summaries and resume guidance. A zeroed project MUST still permit reconciliation. Neither remote lookup errors nor an interrupted batch release unresolved funds.

## Modified

## Removed

## Decisions

- A pending batch returns job rows in `settled`, `skipped`, and `outstanding`. `settled` lists newly confirmed charges, `skipped` includes previously settled jobs and jobs without an eligible remote ID, and `outstanding` lists every still-unsettled job, including those skipped for manual settlement. An individual lookup failure or a batch deadline still returns the partial receipt.
- Valid OpenRouter records whose cost is absent or null can be delayed metadata. A mismatched generation ID or malformed non-null amount is an invalid record and does not qualify for a timed retry.
- `project.budget()` returns the budget fields as a dictionary and `project.jobs()` returns the ledger rows in recorded order. `cue next` exposes the corresponding `budget` and `jobs` under `billing` when there is billing activity, alongside the production handoff.
- Unsettled job rows in hosted and resume summaries expose scoped `next_args`. Use `sync-cost JOB` for a remote lookup and `charge JOB <micros> --reason <verification reason>` when manual settlement is required.
- The batch accepts whole seconds for `--wait` and defaults to zero. Timed batches make an initial pass in ledger order and pause 250 ms between retry rounds, with HTTP 500, 502, 503, and 504 treated as transient server errors.
- Batch receipts list jobs in ledger order and include the latest lookup diagnostic for each outstanding job whose lookup failed.

## Notes

- The evals create distinct attempts through public casting quotes, grants, and intercepted submissions. They use the retained synthetic MP3, simulated credentials, and injected transports. Coverage includes one-pass and timed retry behavior, skipping settled and missing-ID jobs, charge persistence during another lookup, preserving holds after interruption at a zero limit, and ledger parity before and after manual settlement.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(200|201)_' -count=1 -v` compiled and reached fail-first assertions for both IDs. The current `sync-cost` rejects `--pending` with `USAGE` before making a billing GET. The hosted script reports that `project.budget()` is missing, and `next` omits `billing`. The preceding public fixture operations, single-job billing lookup, and manual settlement succeeded.
- For CUE-200, implementation can extend the disposable `packages/cue/internal/entry/spend_settlement.go` handler and the dispatch and help in `run.go` and `help.go`. The retained transport injection and per-job transaction in `packages/cue/internal/project/spend_settlement.go` are available.
- For CUE-201, the disposable ledger readers in `packages/cue/internal/project/spend_budget.go` can supply the project snapshot used by `inspection.go` and the resume path in `setup.go`. The hosted registry and query bindings in `packages/cue/internal/hosted/registry.go` and `editorial.go` and the resume response in `packages/cue/internal/entry/run.go` can expose those summaries. The public boundary already supports the evals.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify pending-billing --json` exited zero for the evals phase. Fireweed reported 1,295 passing cases and eight expected failures, two for CUE-200 and six for CUE-201. Its only diagnostics were the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(148|179|198|199|200|201)_' -count=1` passed, including the deferred saved-copy and casting spend checks and both pending-billing requirements. The focused billing cases used simulated credentials and injected transports.
- The offline CLI help check showed both `sync-cost` forms. The API registry documented `project.budget()` and `project.jobs()` in both eval and run modes.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify pending-billing --json` exited zero in the implementation phase. All 1,303 cases passed, including the two CUE-200 cases and six CUE-201 cases. Fireweed emitted only the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.

## Audit

No findings; checked CUE-200, CUE-201
## Provenance

- evals 2026-12-23T08:39:04.239148Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1303 failing=8 passing=1295
- audit 2026-12-23T08:39:31.516339Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T08:50:22.124074Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1303 failing=0 passing=1303

