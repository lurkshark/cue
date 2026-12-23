---
module: cue
phase: applied
run: 20261223T072523-a5dba4af8c7b9c004d820c8e
---

## Motivation

Two agents must not purchase the same recording or spend the same balance.

## Interface

cue submit, budget, jobs, estimate. Use independent invocations against one project and a transport barrier at the first POST.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### CUE-193
Before the transport observes a request, other invocations MUST see an attempt and its exact hold. Serialize budget checks with durable reservation. Competing different requests that only fit one at a time MUST yield one submit and a budget refusal. Block new orders with unreserved unknown costs.

### CUE-194
Identical concurrent submissions and repeated commands after restart MUST reuse an existing receipt or return the pending attempt, never another POST or hold. Check cache before requiring new spending. A known damaged delivery requires recovery. Repeated intent cannot silently regenerate it.

## Modified

## Removed

## Decisions

- Replaying a retained provider job requires a quote and its matching project-local grant. The replay uses the live project revision and the original job fields, including a retained failed status, even after the quote or grant deadline.
- A damaged provider delivery returns `RECORDING_RECOVERY_REQUIRED` with the retained job as its subject. A new order blocked by unsettled costs without holds returns `UNRESERVED_PROVIDER_COST` and points to the budget and job ledger.

## Notes

- Added public-boundary evals in `packages/cue/evals/reservation_races_test.go`. The concurrent submissions use independent `RunWith` invocations and a gated transport. Fresh processes read the ledger while the first POST is held and replay the ready receipt after the limit is set to zero. All provider responses come from the local synthetic MP3 fixture.
- The unreserved-cost eval creates an unsettled attempt through `submit` and removes that attempt's hold in the temporary catalog. The public grant command requires a positive reservation for unknown rates. All budget, job, and refusal assertions use the public facade.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(193|194)_' -count=1 -v` reached both assigned IDs. Under CUE-193 the distinct-request race passed, and the unreserved-cost case sent a POST and added a hold. Under CUE-194 concurrent retries returned `SUBMISSION_EXISTS`, ready retries returned `OPENROUTER_AUTH_REQUIRED` or `RECORDING_ALREADY_AVAILABLE`, and a different grant for damaged media sent another POST. The distinct-request race also passed 15 consecutive runs.
- Implementation can update `packages/cue/internal/project/openrouter_submission.go` and `spend_budget.go` for reservation and replay, and `packages/cue/internal/entry/openrouter_submit.go` and `run.go` for returned receipts and diagnostics. The retained facade already supports offline injection.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify reservation-races` passed the evals phase. Fireweed reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The submission path checks the retained job and verified recording cache inside the same SQLite write transaction that checks funding and records a new hold. The POST runs after commit and only for a new reservation.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(148|179|180|188|189|190|191|192|193|194)_' -count=1` passed. Both gated concurrency evals also passed 20 consecutive runs with synthetic responses.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify reservation-races` passed the implementation phase. Fireweed reported the same five existing B02 case-count warnings.
## Audit

No findings; checked CUE-193, CUE-194
## Provenance

- evals 2026-12-23T07:34:26.751898Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1256 failing=9 passing=1246
- audit 2026-12-23T07:34:49.159168Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T07:42:07.911708Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1256 failing=0 passing=1255

