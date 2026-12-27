---
module: cue
---

## Motivation

A script that fits the host memory budget can fail when an ordinary formatting or repetition operation returns the same immutable text. Directors should be able to reuse their text within the budget.

## Interface

Keep the hosted script interface, default limits, accounting for actual allocations and existing limit errors.

## Added

### new:shared-text
For hosted strings and bytes, concatenating an empty value or repeating once in either operand order MUST preserve the value without charging another full copy against the memory budget when storage is shared. Operations that allocate copies MUST remain subject to the memory limit.

## Modified

## Removed

## Decisions

## Notes

Use small synthetic values under a reduced test budget through the hosted public boundary. Compare an unchanged value with each identity operation and verify content as well as success. A five million byte input under an 8 MiB limit is a useful starting point. Include a bounded control requiring real additional storage. Keep existing budget checks and rollback coverage intact. Avoid exposing payloads or exploitation details in diagnostics and notes.
