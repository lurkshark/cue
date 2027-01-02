---
fixes:
    - CUE-594
module: cue
phase: applied
run: 20270102T033157-60713314bbf26267c31f4355
---

## Motivation

An agent often shortens a command's output, for instance with `cue submit order_19 2>&1 | head -1`. The closed pipe ends Cue while paid requests are on their way. The provider charges for the recordings, they never arrive, and Cue will not send those parts again.

## Interface

Once a part has been sent, `cue submit` stays until its answer is stored. This holds when nobody reads its output any more and after one Ctrl-C or SIGTERM.

After an interruption it sends nothing new, waits for the parts already sent, and lists the ones it didn't send. It exits nonzero, and running the command again continues the order. A second interruption ends it immediately, and parts without an answer are then handled as in CUE-594.

## Added

### CUE-672
If its stdout or stderr is closed, `cue submit` MUST continue the order and store every recording and answer that arrives.

### CUE-673
After an interrupt, `cue submit` MUST send no further part and store the answer to every part already sent before it exits. A part that wasn't sent takes no hold. A second interrupt ends the command at once.

## Modified

## Removed

## Decisions

- @spec(CUE-673) Waiting for a part that was sent is limited by the provider's time limit and never by the interrupt.
- @spec(CUE-673) Once an order has a stored submission, its part summaries show durable holds. The grant still shows its allocations, including for unsent parts.

## Notes

Reproduced at `395386e` with the offline provider fixture and a child process whose stderr is a closed pipe. Go ends a process that writes to a closed stdout or stderr with SIGPIPE. `submitOrder` in `packages/cue/internal/command/submit.go` writes "Sending ..." after the hold is stored and while other parts are in flight, so the process ends at the worst moment.

Test closing stdout, stderr and both, with several parts in flight. Check the stored takes, holds and states in a new process, and that running the command again sends only the remaining parts. Also interrupt during `--wait`, where no new answer is owed and the command can end as soon as its requests have returned. `cue sync` writes no holds, but should survive a closed output in the same way.

Fail-first command: `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off GOSUMDB=off go test ./packages/cue/evals -run '^Test_CUE_(594|672|673)_' -count=1 -v`.

- CUE-594 failed on resuming an order after its progress pipe closed. The resumed order still had pending parts and could not deliver all five answers. The four existing CUE-594 evals passed.
- CUE-672 failed with SIGPIPE on closed stdout, closed stderr and both streams, and on the closed-output sync case. Closing stderr also left paid parts without recordings and prevented the fifth request from reaching the fixture.
- CUE-673 failed because the first SIGINT or SIGTERM terminated the process with four answers blocked at the offline provider. A first SIGTERM also killed a submit process while it was polling an existing fal request. The two-signal eval stopped at the first signal on this baseline.

The evals run the public Cue facade in a child process with real pipes and synthetic provider traffic. The command runner and output handling in `packages/cue/internal/command/run.go`, submission dispatch in `submit.go`, and the fal collection path in `fal_orders.go` are implementation-writable. The declared facade needs no stub.

The focused offline evals for CUE-589, CUE-590, CUE-594, CUE-672 and CUE-673 passed. They cover closed output, both interrupt signals, immediate exit on the second signal, fal polling, and resuming the order with only its unsent parts.
## Provenance

- evals 2027-01-02T03:40:24.003847084Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1320 failing=11 passing=1309
- audit 2027-01-02T03:41:15.383619676Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T03:51:42.999282697Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1320 failing=0 passing=1320

## Audit

No findings; checked CUE-672, CUE-673, CUE-594
