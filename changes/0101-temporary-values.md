---
module: cue
---

## Motivation

A director needs predictable memory use while transforming collections. The same work should respect the same limit whether a temporary result is kept or released immediately. An over-budget run must leave the working project unchanged.

## Interface

Keep the existing hosted limits, diagnostics, execution modes and Starlark semantics. The limit applies to peak live values throughout execution.

## Added

### new:temporary-values
Cue MUST count temporary copies of collections and text together with their live inputs against memory_bytes, including intermediate slices and copies in comprehensions. If they exceed the limit even briefly, return LIMIT_EXCEEDED naming memory_bytes and commit nothing. A copy that fits MUST still work and released copies MUST be reusable within the budget.

## Modified

## Removed

## Decisions

## Notes

Use ordinary small, bounded data with a lowered host limit. Cover eval and run, including a staged change and the result after reopening. Keep regression cases safe even on the prior implementation. Keep evidence to requirement IDs, outcomes and verification. Do not include exploitation details, oversized workloads or reproduction instructions in documentation, logs, or change notes.

Check before allocating where possible, preserve slice evaluation order, existing errors and sharing of views. Avoid raising limits or charging every allocation cumulatively.
