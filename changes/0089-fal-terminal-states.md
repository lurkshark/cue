---
module: cue
---

## Motivation

A director waiting on a queued sound needs to know when it has failed. Fal has no failed queue state: a failed request also reaches COMPLETED, and its result endpoint returns an error. Cue leaves that job `queued` for good, even after its charge is settled at zero, and the request can never be ordered again.

If the catalog cannot record fal's acknowledgment, Cue also discards the request ID. The provider may be generating a paid sound that Cue can no longer collect.

## Interface

`cue poll JOB`, `cue recover JOB` and `cue show JOB` keep their arguments. Job detail uses the existing `failure_code` and `http_status` fields for fal results.

## Added

### new:fal-rejected-result
When a COMPLETED request's result returns HTTP 400 or 422, poll MUST exit nonzero and mark the job failed with its `failure_code` and `http_status`. The hold stays until the charge is confirmed. Later polls MUST report the same failure without a request.

### new:fal-missing-result
After COMPLETED, any other unsuccessful result response MUST leave the job queued and pollable, and show its `failure_code` and `http_status`. Once the charge is settled, a new quote and an unused grant can order the request again. The earlier job stays pollable, and a recording that arrives late MUST be retained as its own take.

### new:keep-fal-acknowledgment
When fal accepts a request but the catalog cannot record it, submit MUST fail, report the job and `request_id`, and keep that ID with the job across restarts. `recover JOB` MUST restore the queued job without a network call or second submission. Polling then continues normally.

## Modified

## Removed

## Decisions

## Notes

HTTP 400 and 422 are the only responses treated as final, because authentication, rate-limit and server errors say nothing certain about the generation. Fal's official JavaScript client, version 1.11.0, defines only IN_QUEUE, IN_PROGRESS and COMPLETED. Check the choice of final codes against fal's current error documentation before approving this change, because that site was unreachable when it was written.

Reordering after settlement follows the rules that 0088-reorder-failed-request adds. Keeping the request ID can use the same storage as 0087-keep-paid-bytes.
