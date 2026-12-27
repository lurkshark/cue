---
fixes:
    - CUE-074
module: cue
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
