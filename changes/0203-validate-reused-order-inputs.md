---
module: cue
fixes:
  - CUE-583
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
