---
module: cue
phase: applied
run: 20261227T084942-6e8e9c5f1028049a99cbfaec
---

## Motivation

A script that fits the host memory budget can fail when an ordinary formatting or repetition operation returns the same immutable text. Directors should be able to reuse their text within the budget.

## Interface

Keep the hosted script interface, default limits, accounting for actual allocations and existing limit errors.

## Added

### CUE-248
For hosted strings and bytes, concatenating an empty value or repeating once in either operand order MUST preserve the value without charging another full copy against the memory budget when storage is shared. Operations that allocate copies MUST remain subject to the memory limit.

## Modified

## Removed

## Decisions

## Notes

Use small synthetic values under a reduced test budget through the hosted public boundary. Compare an unchanged value with each identity operation and verify content as well as success. A five million byte input under an 8 MiB limit is a useful starting point. Include a bounded control requiring real additional storage. Keep existing budget checks and rollback coverage intact. Avoid exposing payloads or exploitation details in diagnostics and notes.

Fail-first verification used `CGO_ENABLED=0 go test -count=1 -v ./packages/cue/evals -run 'Test_CUE_(225|226|227|244|248)_'` with an offline module cache and a writable Go build cache. All eight identity cases returned `LIMIT_EXCEEDED` for `memory_bytes`. Both unchanged-value baselines passed. The allocation controls rejected the smaller budget and returned the expected content with the larger budget. Existing CUE-225, CUE-226, CUE-227, and CUE-244 evals passed, including rollback checks.

The implementation-writable file for the binary-operation memory checks is `packages/cue/internal/hosted/memory_syntax.go`.

Implementation verification passed for CUE-225, CUE-226, CUE-227, CUE-244, and CUE-248, including all eight identity cases, the allocation controls, and rollback checks. Full `fireweed verify shared-text` passed with CGO disabled and Go module downloads disabled.

## Provenance

- evals 2026-12-27T08:54:25.793376Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1571 failing=11 passing=1560
- audit 2026-12-27T08:54:54.112127Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T09:01:36.206354Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1571 failing=0 passing=1571

## Audit

No findings; checked CUE-248
