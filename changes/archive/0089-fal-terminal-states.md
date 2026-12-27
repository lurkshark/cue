---
module: cue
phase: applied
run: 20261227T013832-ccf95112f5e885823ae3f864
---

## Motivation

A director waiting on a queued sound needs to know when it has failed. Fal has no failed queue state: a failed request also reaches COMPLETED, and its result endpoint returns an error. Cue leaves that job `queued` for good, even after its charge is settled at zero, and the request can never be ordered again.

If the catalog cannot record fal's acknowledgment, Cue also discards the request ID. The provider may be generating a paid sound that Cue can no longer collect.

## Interface

`cue poll JOB`, `cue recover JOB` and `cue show JOB` keep their arguments. Job detail uses the existing `failure_code` and `http_status` fields for fal results.

## Added

### CUE-219
When a COMPLETED request's result returns HTTP 400 or 422, poll MUST exit nonzero and mark the job failed with its `failure_code` and `http_status`. The hold stays until the charge is confirmed. Later polls MUST report the same failure without a request.

### CUE-220
After COMPLETED, any other unsuccessful result response MUST leave the job queued and pollable, and show its `failure_code` and `http_status`. Once the charge is settled, a new quote and an unused grant can order the request again. The earlier job stays pollable, and a recording that arrives late MUST be retained as its own take.

### CUE-221
When fal accepts a request but the catalog cannot record it, submit MUST fail, report the job and `request_id`, and keep that ID with the job across restarts. `recover JOB` MUST restore the queued job without a network call or second submission. Polling then continues normally.

## Modified

## Removed

## Decisions

If multiple attempts tied to the same regeneration choice deliver recordings, the first verified delivery remains linked to that choice. Each later delivery remains available as a separate take.

## Notes

HTTP 400 and 422 are the only responses treated as final, because authentication, rate-limit and server errors say nothing certain about the generation. Fal's official JavaScript client, version 1.11.0, defines only IN_QUEUE, IN_PROGRESS and COMPLETED. Check the choice of final codes against fal's current error documentation before approving this change, because that site was unreachable when it was written.

Reordering after settlement follows the rules that 0088-reorder-failed-request adds. Keeping the request ID can use the same storage as 0087-keep-paid-bytes.

Two evals in the first run read the synthetic MP3 after the fixture changed directories. This run loads the MP3 before creating the production, retaining every assertion. The previous implementation is saved in `refs/fireweed/attempts/fal-terminal-states/1`. The implementation worker can reuse its changes under `packages/cue/internal` and check them against the corrected evals with the standard environment.

Fal's result endpoint passes through model errors. The API reference documents HTTP 422 for model validation and HTTP 400 for a request still in progress. Fal also lists HTTP 400 for malformed requests. The evals apply the specified HTTP 400 rule only after a matching COMPLETED status. Confirm during approval whether the still-in-progress response can also follow that status. [Result API reference](https://fal.ai/docs/api-reference/inference-api/queue/result) · [Model errors](https://fal.ai/docs/documentation/model-apis/errors)

Fail-first verification used `CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_(219|220|221)_' -count=1 -v` with all provider exchanges intercepted. All three IDs failed on existing behavior.

- CUE-219 left both HTTP 400 and 422 result failures queued without `failure_code` or `http_status`. A repeat poll with a fake key attempted another status GET.
- CUE-220 left nonterminal result diagnostics out of `show` and still reported the original attempt as pending in `estimate` after manual settlement, preventing the fresh quote.
- CUE-221 omitted `request_id` from the submit error when the catalog writer was locked after the POST. After the lock was released, `recover` in a fresh process returned `RECORDING_RECOVERY_REQUIRED` for the same job.

The existing cue evals passed with CUE-219 through CUE-221 excluded. The existing fal queue, catalog contention, and reorder evals also passed after the shared fal fixture update.

The implementation-writable paths are under `packages/cue/internal`. For CUE-219 and CUE-220, the result handling and job reads are in `entry/fal_queue.go`, `project/fal_queue.go`, and `project/spend_budget.go`. Reordering and late receipt retention use `project/provider_submission.go`, `project/recording_quotes.go`, and `project/provider_delivery.go`. For CUE-221, the enqueue and recovery paths are in `entry/fal_queue.go`, `entry/run.go`, `project/fal_queue.go`, `project/provider_delivery.go`, and `project/kept_delivery.go`.

Reused the implementation from the saved attempt. The corrected CUE-219 through CUE-221 evals and full `fireweed verify fal-terminal-states` passed with `CGO_ENABLED=0`, provider credentials unset, and provider exchanges intercepted. Verification reported case-count warnings for unchanged requirement IDs.

Fal's result documentation describes HTTP 400 for a request still in progress and leaves open whether that response can follow a matching `COMPLETED` status. The implementation follows CUE-219 for that sequence. [Result API reference](https://fal.ai/docs/api-reference/inference-api/queue/result)
## Audit

No findings; checked CUE-219, CUE-220, CUE-221
## Provenance

- evals 2026-12-27T01:40:07.137159Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1422 failing=11 passing=1411
- audit 2026-12-27T01:40:43.215116Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T01:44:23.394641Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1422 failing=0 passing=1422

