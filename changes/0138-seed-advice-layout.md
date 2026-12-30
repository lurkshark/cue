---
module: cue
---

## Motivation

OpenRouter no longer accepts the supplier that version 1 of its built-in strategies asks for, so Cue tells producers which strategy to use for new orders. On a layered project, casting auditions and line tests name the integrated one. A producer who follows that advice changes the layout of the whole production, and its finished recordings no longer match.

## Interface

## Added

### new:sample-seed-warning
When a casting audition or line test asks OpenRouter for the Seed supplier `bytedance`, its quote MUST say in `guidance` that OpenRouter no longer accepts that supplier and name the strategy to use for new orders. This applies to `cast`, `test-line`, `production.quote` and `show QUOTE`. The sample can still be quoted.

### new:seed-advice-layout
Every warning about the `bytedance` supplier MUST name the version 2 strategy with the same layout as the project's strategy. That is `layered-scene@2` for a layered project and `integrated-scene@2` for an integrated one, including for a custom strategy. It never names the other layout. A quote that asks for `seed` or uses fal has no such warning.

## Modified

## Removed

## Decisions

## Notes

Found in the review of pull request #46, which implements the changes up to 0137. This change needs `current-seed-supplier` from that queue.

`supplierWarning` in `project/strategy.go` picks the layout from the route's adapter. `auditionRoute` in `project/casting.go` replaces that adapter with `seed-audition` or `seed-line-test`, so a layered project gets the integrated name. The existing evals look only at `show` and `estimate`. A prototype took the warning from the route before its adapter was replaced and added it to the guidance of the sample.

A quote saved before this change keeps its old text until it expires.
