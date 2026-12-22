---
module: cue
phase: applied
run: 20261222T142331-d2858678d1f6649a899a8a6c
---

## Motivation

A producer's source and an imported recipe are untrusted data until explicitly invoked.

## Interface

cue run, cue eval, cue show PAGE. Expose actual limits in cue api limits.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### CUE-073
The runtime MUST expose no ambient filesystem, process, environment, credentials, network, database, arbitrary load or implicit module execution. Reject capability misuse with a structured failure. Evaluate script strings as data except the explicit program input. eval MUST reject mutation and output effects.

### CUE-074
Enforce finite documented limits on program and argument bytes, interpreter steps, result size and execution time. Host work MUST debit decoded frames, scratch, graph and audio budgets as corresponding functions land. On exhaustion return LIMIT_EXCEEDED and leave no committed work. Supply a deterministic way to exercise small limits.

### CUE-075
Large reports MUST return bounded summaries, requested fields, total and omitted counts and a snapshot-bound continuation. show MUST page the same results without leakage after a project switch. Expired pages return a rerun action. No implicit encoded media.

## Modified

## Removed

## Decisions

- `cue api limits` reports effective integer ceilings in `limits` as `program_bytes`, `argument_bytes`, `steps`, `result_bytes`, and `time_ms`. The host can lower individual ceilings with a JSON object in `CUE_HOST_LIMITS` via the supplied environment lookup. Program bytes count the explicit source, argument bytes count separate hosted command operands such as a script path, and result bytes cover the whole successful JSON receipt.
- A paged collection uses `items` for ordinary summaries or `fields` and `rows` for an explicit projection. Each page has `total` and the remaining `omitted` count. A continuation carries `next` and `expires_at` in Unix milliseconds. `show PAGE` returns the page fields with the originating project and revision. At expiry, return `REPORT_PAGE_EXPIRED` with guidance to rerun the original query.

- Argument bytes default to 64 KiB, and each run, eval, or page receipt defaults to 1 MiB. Positive integer overrides can lower those ceilings, and hosted captures are limited to 16 MiB with 128 levels of nesting.
- Report pages expire after one hour in the user cache and are scoped to the resolved project root and marker identity. If an individual remaining row cannot fit in a page, return `LIMIT_EXCEEDED` instead of issuing an unusable continuation.

## Notes

- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_07[345]_' -count=1` compiled and failed through the public facade for all three assigned IDs. CUE-073 accepted `eval print(...)` and returned `null`. CUE-074 returned `API_SYMBOL_NOT_FOUND` for `api limits` and accepted inputs and output beyond the injected small ceilings. CUE-075 returned the full 1,910-byte projection against a 1,024-byte ceiling with no continuation, and returned the full array from large `eval`.
- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/... -skip 'Test_CUE_07[345]_' -count=1` passed the preceding suite. `GOPROXY=off CGO_ENABLED=0 fireweed verify host-boundaries` passed the evals phase with existing case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- The elapsed-time eval holds the injected wall clock fixed and runs the same bounded lookup workload successfully with the default ceiling. Frame, scratch, graph, and audio accounting will have public evals when hosted operations that consume those budgets land.
- Implementation can enforce capability and execution limits in `packages/cue/internal/hosted/execute.go` and route the API topic, input budgets, and result envelopes in `packages/cue/internal/entry/hosted.go`. `packages/cue/internal/entry/run.go` can route project-scoped `show` using its existing resolver and supplied clock. Page encoding and storage can live in new disposable files under the relevant internal packages. The retained facade already builds, so the evals need no stub.
- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_07[0-5]_' -count=1` passed through the retained facade.
- `GOPROXY=off CGO_ENABLED=0 fireweed verify host-boundaries` passed the impl phase with the existing case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- A CGO-disabled CLI smoke check used a temporary local project. It reconstructed ordinary and projected report pages across processes, rejected a computed eval mutation, confirmed that an oversized row left no new cache snapshot, and returned `LIMIT_EXCEEDED` under a 40 ms deadline while the catalog was locked. Starlark cancellation is cooperative at interpreter checkpoints. Catalog reads and host result processing also observe the monotonic deadline.

## Audit

No findings; checked CUE-073, CUE-074, CUE-075
## Provenance

- evals 2026-12-22T14:30:10.44926Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=504 failing=15 passing=484
- audit 2026-12-22T14:30:35.988613Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T14:39:08.274838Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=504 failing=0 passing=499

