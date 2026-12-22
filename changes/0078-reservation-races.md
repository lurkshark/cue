---
module: cue
---

## Motivation

Two agents must not purchase the same recording or spend the same balance.

## Interface

cue submit, budget, jobs, estimate. Use independent invocations against one project and a transport barrier at the first POST.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### new:reservation-races-atomic
Before the transport observes a request, other invocations MUST see an attempt and its exact hold. Serialize budget checks with durable reservation. Competing different requests that only fit one at a time MUST yield one submit and a budget refusal. Block new orders with unreserved unknown costs.

### new:reservation-races-once
Identical concurrent submissions and repeated commands after restart MUST reuse an existing receipt or return the pending attempt, never another POST or hold. Check cache before requiring new spending. A known damaged delivery requires recovery. Repeated intent cannot silently regenerate it.

## Modified

## Removed

## Decisions
