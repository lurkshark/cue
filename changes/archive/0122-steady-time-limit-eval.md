---
eval_fix:
    - CUE-074
module: cue
phase: applied
run: 20261228T082010-84d068ed80c8d2dd0fd4d2ca
---

## Motivation

`Test_CUE_074_TimeLimitInterruptsSingleOperations` fails on correct code when the machine is short of CPU. It passed 6 of 6 runs on four cores, failed 4 of 8 on two, and failed all 4 on one.

The eval runs commands inside the test process. A script that Cue has given up on keeps using the CPU there until its operation ends, which can't happen in the real command because the process exits. By the time the eval retries the apply, up to three of those operations compete with it for a 300 ms limit. The retry then times out too.

## Interface

## Added

## Modified

## Removed

## Decisions

## Notes

These corrections passed 8 of 8 runs on two cores and 3 of 3 on four:

- Run the final apply retry under the default limits. It checks that the key is free, and has no reason to run under a short limit.
- Raise the limit for the slow operations from 300 ms to 1 second, and the longest accepted response from 1 second to 2.5 seconds. A slow machine then has time to reach the right line.
- Make each operation about twice as long, so that it still outlasts the longest accepted response. The scratch version used `max(range(300000000))`, lists of 2,000 rows, and a tuple 29 levels deep.

The corrected eval must still fail on code that waits for the operation. On the code from before the time limit was fixed, its three cases returned after 6.6, 6.8 and 4.6 seconds and failed.

The updated eval passed six fresh test processes pinned to one CPU and six pinned to two CPUs. Against `3baaf9e`, all three cases failed the 2.5-second response bound on both runs. On the repeat, the built-in, list equality, and dictionary key cases returned after 7.67, 7.15, and 4.94 seconds, respectively.

The full Cue module passed the Fireweed eval hook on four CPUs with CGO disabled. Both reports recorded 1,619 tests and subtests with no failures or skips.
The first controller check timed out in the unrelated CUE-228 active mix. Its rerun passed without edits. The isolated audit found no gaps in CUE-074. After the workspace rejected the spec file mode under umask 0077, a manual review confirmed the coverage and recorded the audit.

## Audit

No findings; checked CUE-074
## Provenance

- evals 2026-12-28T08:37:32.405978041Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1619 failing=0 passing=1619
- audit 2026-12-28T08:38:13.701574324Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-28T08:38:25.458701024Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1619 failing=0 passing=1619

