---
module: cue
phase: applied
run: 20261223T091515-189d7127d3affd89fdda5141
---

## Motivation

The existing alternative route can queue a sound while dialogue remains synchronous. Preserve it without requiring a live fal account.

## Interface

cue submit QUOTE --grant ID; cue poll JOB. Use RunWith fixture responses only.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### CUE-202
For an authorized fal quote, Cue MUST require FAL_KEY and send the validated body to https://queue.fal.run/bytedance/seed-audio-1.5/text-to-audio with Key authentication under the same reservation rules. Validate request_id and persist queued state without a second submission on retry. The same attachment authorization checks apply before enqueueing. Reject withdrawn references without a request.

### CUE-203
Cue MUST use GET under https://queue.fal.run/bytedance/seed-audio-1.5/requests/ID/status and preserve queued work on IN_QUEUE or IN_PROGRESS. Verify identity and fetch the corresponding result only on COMPLETED. Reject unknown or conflicting states without inventing completion.

### CUE-204
Accept only HTTPS audio.url at fal.media or a true subdomain with no credentials, explicit port or redirects. Send no provider authorization to the media host. Bound and verify audio before binding its receipt. Keep the cost outstanding until confirmed manually. Repeated polls MUST reuse the local result.

## Modified

## Removed

## Decisions

- Poll uses the retained request ID as a single path segment at `/bytedance/seed-audio-1.5/requests/ID` on the queue origin. The status response identifies that request with `request_id`.
- Poll returns the retained job with local status `queued` during both `IN_QUEUE` and `IN_PROGRESS`.
- Apply the existing 64 MiB speech response limit to fal media downloads, including responses without a declared length.

- Accept fal request IDs of 1–256 ASCII letters, digits, underscores, or hyphens. If the result includes a request ID or status, it must agree with the completed request.

## Notes

- The evals create committed layered and integrated quotes and grant reservations through public commands. `RunWith` intercepts queue, result, media, and dialogue requests with simulated credentials and the existing synthetic MP3 fixture.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_20[234]_' -count=1` compiled and failed on the current command behavior for all three assigned IDs. A valid fal submit returns `UNSUPPORTED_SUBMISSION_PROVIDER`. Polling an unknown local job returns `USAGE` instead of `JOB_NOT_FOUND`. The status and download scenarios that need a queued job stop at their fal submission prerequisite.
- A focused CGO-disabled offline regression run passed both saved-copy spend checks, the casting grant check, fal wire presets, and manual settlement for an existing fal job.
- CUE-202 can extend the disposable submission and wire paths in `packages/cue/internal/entry/openrouter_submit.go` and `packages/cue/internal/project/{openrouter_submission,wire_job}.go`. CUE-203 can add polling through the disposable dispatch and help in `entry/{run,help}.go` and the attempt ledger in `project/spend_budget.go`. CUE-204 can reuse the delivery verification and settlement paths in `project/{openrouter_delivery,spend_settlement}.go`. The retained command boundary already supports the offline transports.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify fal-queue --json` exited zero in the evals phase. Fireweed reported 1,303 passing cases and 27 expected failures, with 10 for CUE-202, 2 for CUE-203, and 15 for CUE-204. The only diagnostics were the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- Read the original offline MP3 before fixture setup changes the working directory. The evals now use the ordinary temporary directory with no fixture symlinks.
- The initial worker verification used a temporary fixture link. Controller verification repeats the full suite after correcting the MP3 reads, with intercepted transports and the normal temporary directory.

## Audit

No findings; checked CUE-202, CUE-203, CUE-204
## Provenance

- evals 2026-12-23T09:18:39.668355Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1330 failing=27 passing=1303
- audit 2026-12-23T09:19:09.234869Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T09:21:13.408713Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1336 failing=0 passing=1336

