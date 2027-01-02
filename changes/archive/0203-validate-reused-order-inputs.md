---
fixes:
    - CUE-583
module: cue
phase: applied
run: 20270101T233342-c8e842860ab8b365a24d305a
---

## Motivation

A script can compile a performance, revise its words and then order the earlier request. If the old line has a verified take, Cue saves a prepared order for it alongside a preview that says the request changed. A director can mistake the old performance for a recording of the revision.

## Interface

Compare each request with both the committed inputs and the script's working inputs when `production.order` is called. Apply the same preview rule to already recorded and pending parts as to parts that would cost money. If an edit changes any included request, return the estimate with guidance to apply the edit first, without order or part IDs. Leave `project.orders` unchanged. Preserve the reuse or pending information and exclude those parts from spending totals.

## Added

## Modified

## Removed

## Decisions

## Notes

Reproduced at `395386e` through the public Go host with the offline Drama fixture and a recorded `performance` in scene 07. Settle the fixture charge, then run the following with different dialogue from the recording.

```python
s = project.scene("07")
old = [r for r in production.compile(s) if r.job == "performance"]
s.line("opening").set_text("The light has gone out.")
report(production.order(old))
```

The impact identifies a changed request. The report gives `prepared`, a new order ID and a `reused` part ID. A new process lists the extra order. Compiling after the edit correctly gives `preview_only` with no IDs. No real provider was contacted.

Cover a previously pending request and a mixed order with one unaffected priced part. A stable match or an unrelated edit must still allow a prepared order. Do not require permission to buy merely to inspect an existing recording.

The CUE-583 eval uses an offline recorded performance and an uncertain submission that still blocks a duplicate. It checks orders for the performance alone and with an unaffected priced bell, including the reuse or pending details, spending totals, and the order list in a new process. It also covers restoring the old inputs only in the working copy and preparing an order after an unrelated edit with zero budget and no provider credentials.

With CGO disabled and provider keys unset, `go test ./packages/cue/evals -run '^Test_CUE_583_' -count=1` built and failed on all six regression cases. Each returned `prepared` with new order and part IDs and persisted an order. The controls for an unrelated edit succeeded. The implementation can change request validation in `packages/cue/internal/project/orders.go`.

Order preparation now checks the committed and working requests before handling reused or pending parts. These parts retain their availability details and skip the pricing and permission checks. The focused CUE-583 tests and `fireweed verify --quick` passed with CGO disabled and provider keys unset.

## Provenance

- evals 2027-01-01T23:39:37.077107343Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1196 failing=9 passing=1187
- audit 2027-01-01T23:40:15.568766518Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T23:45:22.658754427Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1196 failing=0 passing=1196

## Audit

No findings; checked CUE-583
