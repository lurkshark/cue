---
module: cue
---

## Motivation

The Double Shadow exceeded a local hold on one job. The operator needs the actual cost even above a reservation.

## Interface

cue sync-cost JOB, cue charge JOB MICROS --reason TEXT, cue budget, cue jobs.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### new:settle-charges-billing
Cue MUST use an authenticated GET to https://openrouter.ai/api/v1/generation?id=REMOTE_ID. Verify data.id, accept nonnegative decimal data.total_cost and round upward to whole micros without float drift. Mismatched IDs, malformed costs and absent data retain holds. Settled jobs skip lookup.

### new:settle-charges-reconcile
An explicitly verified manual charge MUST settle a missing ID, fal job or uncertain attempt once, including a confirmed zero. Reject conflicting settlement, missing reason and invalid amount. Replace the hold with the actual charge and show excess per job and in aggregate without double counting. Preserve uncertainty about delivery separately. A recovered delivery without a provider ID MUST skip remote lookup and offer manual settlement while remaining playable. Until settlement retain its full hold.

## Modified

## Removed

## Decisions
