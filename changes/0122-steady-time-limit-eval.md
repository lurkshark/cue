---
module: cue
eval_fix:
  - CUE-074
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
