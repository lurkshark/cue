---
bases:
    CUE-161: 0fc45142
module: cue
phase: applied
run: 20261229T233410-22394dd313e5ef00c461aa15
---

## Motivation

A producer who picks a built-in OpenRouter strategy today cannot record a Seed scene or sound. Every order asks for the supplier `bytedance`, and OpenRouter now calls it `seed`. A custom strategy is no way around it, because Cue rejects `seed` as invalid. Projects that already have recordings must be able to stay as they are.

## Interface

- New built-in strategies `integrated-scene@2` and `layered-scene@2`.
- Custom strategies can name the supplier `seed` for Seed on OpenRouter.
- Help and API examples that choose an OpenRouter strategy use version 2.

## Added

### CUE-270
Seed requests from `integrated-scene@2` and `layered-scene@2` MUST ask OpenRouter for the supplier `seed`. So do casting auditions and line tests when the project's strategy has no Seed route to use. Apart from the supplier, version 2 sends what version 1 sends.

### CUE-271
An imported strategy MUST be able to name `seed` or `bytedance` as the supplier for Seed on OpenRouter. On fal, `seed` is still invalid.

### CUE-272
Moving a project from version 1 to version 2 MUST mark only recordings from a Seed route as changed. Layered dialogue stays unchanged, and every selected take stays selected. A project that stays on version 1 keeps its request digests, matching recordings and approvals.

### CUE-273
The `limitations` text of `integrated-scene@1` and `layered-scene@1` MUST say that OpenRouter no longer accepts their Seed supplier and name the version to use instead. An estimate row for a Seed job that asks OpenRouter for `bytedance` MUST give the same warning in `guidance`, including for a custom strategy. The job can still be quoted.

## Modified

### CUE-161
Cue MUST ship versioned integrated-scene@2 and layered-scene@2 via OpenRouter and integrated-fal@1 and layered-fal@1 with Seed jobs routed through fal. It also ships integrated-scene@1 and layered-scene@1 for projects that use them, listed after the others. List layout, cost basis, reference requirements, limitations and agent guidance during intake. Let custom definitions work without rebuilding the binary. Pin the chosen definition to the project.

## Removed

## Decisions

- current-seed-supplier: Version 1 keeps `bytedance`. The supplier is part of each request digest, so changing it in place would mark finished recordings as changed.
- current-seed-supplier: Cue warns about a version 1 Seed quote and does not block it. Cue cannot check offline whether OpenRouter would accept the order.

## Notes

Issue #22. Needs the change that lets `providers` accept `seed`. The issue also asks for an online check that compares a strategy's supplier with OpenRouter's current list. That is left out, and the provider's own reason covers the same failure once an order is refused.

The 23-scene production imported its recordings against version 1 requests. It should stay on version 1.

The built-in list, the custom route check and `seedCompany` are in `project/strategy.go`. The audition fallback is `auditionRoute` in `project/casting.go`. `layoutKey` and `recordingDependency` use version 1 as the baseline for older projects, so that baseline must stay. The estimate row is built in `summarizeQuote`.

A prototype gave these results. On a layered project, `cue impact strategy layered-scene@2` left the dialogue recording unchanged and marked the two Seed sounds as changed. On an integrated project it marked the performance as changed.

`cue-design.md` shows `project.set_strategy("integrated-scene@1")`. It is a protected file, so update it in a separate commit.
## Provenance

- evals 2026-12-29T23:40:32.012942152Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1633 failing=14 passing=1619
- audit 2026-12-29T23:40:54.783901642Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-29T23:45:31.612399243Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1633 failing=0 passing=1633

## Audit

No findings; checked CUE-161, CUE-270, CUE-271, CUE-272, CUE-273
