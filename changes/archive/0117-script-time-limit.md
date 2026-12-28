---
audit_rounds: 1
fixes:
    - CUE-074
module: cue
phase: applied
run: 20261228T000519-7ab682c184af692a04d68145
---

## Motivation

A script can run far past its time limit. The design says to "bound interpreter steps, argument sizes, graph size, decoded frames, memory, scratch space, output media, and elapsed time", even when a single expression does the work. Cue checks the clock between script steps and inside its audio work, but it can't stop one built-in operation that is already running. With the default limit of 5 seconds, a comparison of two nested lists was still running after 25 seconds. The agent gets no JSON and no error until something kills the process.

## Interface

`cue run` and `cue eval` return `LIMIT_EXCEEDED` for the time limit soon after it passes, whatever the script is doing. The error keeps the line that was running.

## Added

## Modified

## Removed

## Decisions

## Notes

Reproduced on the current build. Each script stays within the step and memory limits:

| Script | `time_ms` | Returned after |
| --- | --- | --- |
| `==` on two lists nested three deep, 3,000 items each | 5,000 | Still running at 25 s |
| A dict key made of 34 nested pairs, `t = (t, t)` | 5,000 | Still running at 25 s |
| `all(range(1, 2000000000))` | 5,000 | 12.1 s |
| `max(range(100000000))` | 300 | 1.9 s |

Audio joins, gain, listening clips, JSON reports and the impact preview respect the limit already.

For the evals, lower `time_ms` through `CUE_HOST_LIMITS` and compare elapsed time with a generous margin. Pick inputs that take a few seconds without the fix. `max(range(100000000))`, `==` on lists of 1,000 by 1,000 by 200 shared items, and a dict key of 27 nested pairs all work. Cover one built-in function, one operator and one `cue eval` expression. Check the reported line, that earlier reports are gone and that `--apply` commits nothing.

A prototype ran `script.program.Init` and `starlark.EvalExprOptions` in a goroutine and waited for the result or the deadline plus 100 ms. All of the scripts above then returned within about 120 ms of their limit, and all 1,614 existing cue evals passed or skipped as before. Points to carry over:

- `Thread.Cancel` already fires at the deadline, so the abandoned goroutine stops at its next script step. The short grace period lets ordinary scripts and audio work stop by themselves first.
- Wrap the timeout in a `starlark.EvalError` with `thread.CallStack()`. Without it the error reports line 1.
- After the deadline, the abandoned goroutine must not touch the project, the transaction or the audio budgets. A host function used as a `key` is the case to check, because Starlark calls it from inside `sorted`, `min` or `max`.
- Leave the 5-second default and the other limits alone.

The fail-first eval lowers `time_ms` to 300 and allows one second for the command to return. In the standard CGO-disabled build, the current implementation returned `LIMIT_EXCEEDED` after 2.55 seconds for `max` during apply, 3.57 seconds for list equality during preview, and 2.48 seconds for dictionary key hashing in `cue eval`. The expression reported line 1, although the dictionary was on line 2. The eval checks that earlier reports are discarded, the project retains its original scene document and revision, and a subsequent apply can reuse the key. The 32 other selected evals for CUE-070 through CUE-078 and CUE-225 through CUE-227 passed.

The writable implementation for deadline enforcement and source locations is in `packages/cue/internal/hosted/execute.go`. The host call boundaries are in `packages/cue/internal/hosted/object.go` and `packages/cue/internal/hosted/recipe.go`, and `packages/cue/internal/entry/hosted.go` owns inspection lifetime and publication. No repository stub is needed.

The CUE-074 regressions passed in the CGO-disabled build. With a 300 ms limit, the built CLI returned `LIMIT_EXCEEDED` on the expected line in 0.42 seconds for `all`, 0.32 seconds for `sorted` with `report` as its key, and 0.41 seconds for a comparison after a script key returned. A separate race-enabled check confirmed that a timed-out run removed its program candidate's temporary PCM before returning.

Full `fireweed verify` passed with 1,619 cue eval cases and the boundary checks.

## Audit

No findings; checked CUE-074
## Provenance

- evals 2026-12-28T00:15:24.324250093Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1618 failing=4 passing=1614
- audit 2026-12-28T00:16:24.583341983Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-28T00:20:05.636087786Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1619 failing=4 passing=1615
- audit 2026-12-28T00:20:44.093146088Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-28T00:40:12.895931888Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1619 failing=0 passing=1619

