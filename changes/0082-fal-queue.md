---
module: cue
---

## Motivation

The existing alternative route can queue a sound while dialogue remains synchronous. Preserve it without requiring a live fal account.

## Interface

cue submit QUOTE --grant ID; cue poll JOB. Use RunWith fixture responses only.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### new:fal-queue-enqueue
For an authorized fal quote, Cue MUST require FAL_KEY and send the validated body to https://queue.fal.run/bytedance/seed-audio-1.5/text-to-audio with Key authentication under the same reservation rules. Validate request_id and persist queued state without a second submission on retry. The same attachment authorization checks apply before enqueueing. Reject withdrawn references without a request.

### new:fal-queue-poll
Cue MUST use GET under https://queue.fal.run/bytedance/seed-audio-1.5/requests/ID/status and preserve queued work on IN_QUEUE or IN_PROGRESS. Verify identity and fetch the corresponding result only on COMPLETED. Reject unknown or conflicting states without inventing completion.

### new:fal-queue-download
Accept only HTTPS audio.url at fal.media or a true subdomain with no credentials, explicit port or redirects. Send no provider authorization to the media host. Bound and verify audio before binding its receipt. Keep the cost outstanding until confirmed manually. Repeated polls MUST reuse the local result.

## Modified

## Removed

## Decisions
