---
module: cue
phase: applied
run: 20261228T221619-c69a8c705cbe84c9602b41bc
---

## Motivation

A script can hit its time limit on an ordinary long scene. Saving a five-minute layered mix with `set_layers` takes 2.2 to 2.5 seconds on a quiet machine, half of the 5 seconds allowed. It took 3.9 seconds when another program shared the core. A slower machine, or a script that saves several long scenes, gets `LIMIT_EXCEEDED` although nothing is wrong with the script.

Raising the limit alone would move the failure to other commands. While a script runs, another command can't save to the same project. It waits 5 seconds and then returns `CATALOG_BUSY`. That is long enough today only because scripts stop after 5 seconds too. With a 15-second script and the current wait, `cue budget --set` failed. A paid submission could fail the same way after the provider has already responded, and then need `cue recover`.

## Interface

`cue api limits` reports 15,000 for `time_ms`. `CUE_HOST_LIMITS` can still lower it. A command that finds the project in use can take up to 20 seconds to return `CATALOG_BUSY`.

## Added

### CUE-268
By default, a script MUST have 15 seconds to finish, and `cue api limits` MUST report that as `time_ms`.

### CUE-269
A command that finds the project catalog in use MUST keep trying for longer than the default script time limit before it returns `CATALOG_BUSY`. If the catalog becomes free in that time, the command succeeds.

## Modified

## Removed

## Decisions

Hosted source is capped at 1 MiB. The interpreter uses a four-million-step budget and requests cancellation after 15 seconds.

A command waits up to 20 seconds for a catalog that another process is using.

## Removed decisions

- script-step-room: Hosted source is capped at 1 MiB. The interpreter uses a four-million-step budget and requests cancellation after five seconds.

## Notes

The two values are `TimeMS` in `packages/cue/internal/hosted/limits.go` and `catalogBusyWait` in `packages/cue/internal/project/catalog.go`. A script's own wait still ends at its deadline.

For CUE-269, hold a read transaction on the catalog from the eval, as `Test_CUE_223_BlockedUpgradeRollsBackAndCanRetry` does, and release it after 7 seconds. `cue budget --set` should then succeed. Today it returns `CATALOG_BUSY` after 5 seconds. One case is enough, because each one spends its time waiting.

Three existing evals wait for `CATALOG_BUSY`, two for CUE-215 and one for CUE-223. They take about 15 seconds longer for each refused command. Leave them as they are.

A scratch version changed only the two values and passed every `cue` eval case. `cue budget --set` succeeded with the catalog held for 7 and 16 seconds, and with a 15-second script running. With the catalog held for 25 seconds it returned `CATALOG_BUSY` after 20.

Before implementation, CUE-268 reported 5,000 ms and the blocked script returned LIMIT_EXCEEDED after 5.03 seconds. CUE-269 returned CATALOG_BUSY after 5.06 seconds. The eval holds the read transaction for 16 seconds so it also catches a catalog wait that ends at the new script deadline. It checks the saved budget after reopening the project.

The built CLI reported 15,000 ms by default, accepted an 8,000 ms host limit and capped a 30,000 ms request at 15,000. Budget writes succeeded after 7- and 16-second locks. A continuously held lock produced CATALOG_BUSY after about 20 seconds and left the previous budget intact.

CUE-228 and CUE-251 hit the new script deadline during a concurrent macOS cross-build. After the build finished, verification passed all 1,622 Cue cases without edits.

## Audit

No findings; checked CUE-268, CUE-269
## Provenance

- evals 2026-12-28T22:26:17.732262977Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1622 failing=6 passing=1616
- audit 2026-12-28T22:26:31.455488735Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-28T22:43:18.262467841Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1622 failing=0 passing=1622

