---
module: cue
fixes:
  - CUE-594
---

## Motivation

An agent often shortens a command's output, for instance with `cue submit order_19 2>&1 | head -1`. The closed pipe ends Cue while paid requests are on their way. The provider charges for the recordings, they never arrive, and Cue will not send those parts again.

## Interface

Once a part has been sent, `cue submit` stays until its answer is stored. This holds when nobody reads its output any more and after one Ctrl-C or SIGTERM.

After an interruption it sends nothing new, waits for the parts already sent, and lists the ones it didn't send. It exits nonzero, and running the command again continues the order. A second interruption ends it immediately, and parts without an answer are then handled as in CUE-594.

## Added

### new:finish-without-reader
If its stdout or stderr is closed, `cue submit` MUST continue the order and store every recording and answer that arrives.

### new:finish-after-interrupt
After an interrupt, `cue submit` MUST send no further part and store the answer to every part already sent before it exits. A part that wasn't sent takes no hold. A second interrupt ends the command at once.

## Modified

## Removed

## Decisions

- @spec(new:finish-after-interrupt) Waiting for a part that was sent is limited by the provider's time limit and never by the interrupt.

## Notes

Reproduced at `395386e` with the offline provider fixture and a child process whose stderr is a closed pipe. Go ends a process that writes to a closed stdout or stderr with SIGPIPE. `submitOrder` in `packages/cue/internal/command/submit.go` writes "Sending ..." after the hold is stored and while other parts are in flight, so the process ends at the worst moment.

Test closing stdout, stderr and both, with several parts in flight. Check the stored takes, holds and states in a new process, and that running the command again sends only the remaining parts. Also interrupt during `--wait`, where no new answer is owed and the command can end as soon as its requests have returned. `cue sync` writes no holds, but should survive a closed output in the same way.
