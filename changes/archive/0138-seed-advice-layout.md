---
module: cue
phase: applied
run: 20261230T033855-e5c24e3ba37dbd44cc102d7a
---

## Motivation

OpenRouter no longer accepts the supplier that version 1 of its built-in strategies asks for, so Cue tells producers which strategy to use for new orders. On a layered project, casting auditions and line tests name the integrated one. A producer who follows that advice changes the layout of the whole production, and its finished recordings no longer match.

## Interface

## Added

### CUE-307
When a casting audition or line test asks OpenRouter for the Seed supplier `bytedance`, its quote MUST say in `guidance` that OpenRouter no longer accepts that supplier and name the strategy to use for new orders. This applies to `cast`, `test-line`, `production.quote` and `show QUOTE`. The sample can still be quoted.

### CUE-308
Every warning about the `bytedance` supplier MUST name the version 2 strategy with the same layout as the project's strategy. That is `layered-scene@2` for a layered project and `integrated-scene@2` for an integrated one, including for a custom strategy. It never names the other layout. A quote that asks for `seed` or uses fal has no such warning.

## Modified

## Removed

## Decisions

## Notes

Found in the review of pull request #46, which implements the changes up to 0137. This change needs `current-seed-supplier` from that queue.

`supplierWarning` in `project/strategy.go` picks the layout from the route's adapter. `auditionRoute` in `project/casting.go` replaces that adapter with `seed-audition` or `seed-line-test`, so a layered project gets the integrated name. The existing evals look only at `show` and `estimate`. A prototype took the warning from the route before its adapter was replaced and added it to the guidance of the sample.

A quote saved before this change keeps its old text until it expires.

- The focused CUE-307 and CUE-308 evals reproduced the wrong recommendation on built-in and custom layered projects. Casting, line tests, hosted quotes and their reopened quotes all named `integrated-scene@2`. Integrated projects passed. The sample route and quote guidance are in the implementation-writable project package.
- The focused Seed, casting and line-test evals passed after taking the warning from the original strategy route. The sample adapter and request digest inputs are unchanged.

## Provenance

- evals 2026-12-30T03:47:03.455511774Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1675 failing=4 passing=1671
- audit 2026-12-30T03:47:10.890297782Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-30T03:55:06.338011647Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1675 failing=0 passing=1675

## Audit

No findings; checked CUE-307, CUE-308
