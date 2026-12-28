---
module: cue
phase: applied
run: 20261228T083839-d720dc13fb6f0cba184d6327
---

## Motivation

Cue now checks the time limit before most operations in a script. Those checks count toward the script's step limit, so scripts reach it sooner. A loop that looks up, compares and adds values used to manage about 50,000 passes and now manages 25,000. Another loop dropped from 100,000 to 25,000. An agent that audits a long book in one script gets less done before `LIMIT_EXCEEDED`, although its script did nothing new.

The step limit exists to stop runaway scripts. The time and memory limits now do that too, so it can be higher.

## Interface

`cue api limits` reports 4,000,000 for `steps`. `CUE_HOST_LIMITS` can still lower it.

## Added

### CUE-267
With the default limits, a script MUST be able to finish a loop of 50,000 passes in which each pass looks up a dictionary value, compares it with the loop counter and adds two whole numbers.

## Modified

## Removed

## Decisions

Hosted source is capped at 1 MiB. The interpreter uses a four-million-step budget and requests cancellation after five seconds.

## Removed decisions

- hosted-inspection: Hosted source is capped at 1 MiB. The interpreter uses a one-million-step budget and requests cancellation after five seconds.

## Notes

The limit is `Steps` in `packages/cue/internal/hosted/limits.go`.

This is the loop body for the new spec, with `d = {"k": 1}`:

```python
x = d["k"] == i
y = i + 1
```

It managed about 49,950 passes before the time limit was fixed, 24,975 after, and 99,900 with four million steps. Nine other loop bodies all managed at least as many passes as they did originally. The slowest of them used its whole budget in 0.22 seconds.

Before implementation, CUE-267 saw 1,000,000 steps through the API and the 50,000-pass loop failed on line 4 with LIMIT_EXCEEDED for steps. The default is in internal/hosted/limits.go.
## Provenance

- evals 2026-12-28T08:42:00.02182746Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1620 failing=1 passing=1619
- audit 2026-12-28T08:42:33.131491724Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-28T08:50:02.038484399Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1620 failing=0 passing=1620

## Audit

No findings; checked CUE-267
