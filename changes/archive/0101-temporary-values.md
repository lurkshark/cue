---
module: cue
phase: applied
run: 20261227T065839-ec816a3516707291ce3c5457
---

## Motivation

A director needs predictable memory use while transforming collections. The same work should respect the same limit whether a temporary result is kept or released immediately. An over-budget run must leave the working project unchanged.

## Interface

Keep the existing hosted limits, diagnostics, execution modes and Starlark semantics. The limit applies to peak live values throughout execution.

## Added

### CUE-244
Cue MUST count temporary copies of collections and text together with their live inputs against memory_bytes, including intermediate slices and copies in comprehensions. If they exceed the limit even briefly, return LIMIT_EXCEEDED naming memory_bytes and commit nothing. A copy that fits MUST still work and released copies MUST be reusable within the budget.

## Modified

## Removed

## Decisions

## Notes

Use ordinary small, bounded data with a lowered host limit. Cover eval and run, including a staged change and the result after reopening. Keep regression cases safe even on the prior implementation. Keep evidence to requirement IDs, outcomes and verification. Do not include exploitation details, oversized workloads or reproduction instructions in documentation, logs, or change notes.

Check before allocating where possible, preserve slice evaluation order, existing errors and sharing of views. Avoid raising limits or charging every allocation cumulatively.

CUE-244 fail-first verification reproduced across three CGO-disabled runs. The current implementation accepted over-budget `eval` and `run --apply` cases. The fitting-copy, released-memory, and slice compatibility controls passed. Existing evals for CUE-074, CUE-076, CUE-077, and CUE-225 through CUE-227 also passed.

CUE-244 passed full CGO-disabled Fireweed verification with 1,535 passing cases. Over-budget eval and apply returned `LIMIT_EXCEEDED` for `memory_bytes`. Reopening confirmed that the failed apply discarded the staged change. Fitting copies, reuse of released memory, and slice compatibility passed.

## Audit

No findings; checked CUE-244
## Provenance

- evals 2026-12-27T07:04:38.707598Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1535 failing=5 passing=1530
- audit 2026-12-27T07:05:19.175719Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T07:16:00.229921Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1535 failing=0 passing=1535

