---
module: cue
---

## Motivation

Cue now checks the time limit before most operations in a script. Those checks count toward the script's step limit, so scripts reach it sooner. A loop that looks up, compares and adds values used to manage about 50,000 passes and now manages 25,000. Another loop dropped from 100,000 to 25,000. An agent that audits a long book in one script gets less done before `LIMIT_EXCEEDED`, although its script did nothing new.

The step limit exists to stop runaway scripts. The time and memory limits now do that too, so it can be higher.

## Interface

`cue api limits` reports 4,000,000 for `steps`. `CUE_HOST_LIMITS` can still lower it.

## Added

### new:script-loop-room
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
