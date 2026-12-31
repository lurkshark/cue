---
module: cue
---

## Motivation

fal queues a request and delivers later. An order has to be able to hold parts from both providers and treat them alike.

## Interface

`cue submit` queues parts for strategies that use fal and leaves them `pending`. `cue sync` collects them. `cue submit ORDER --wait SECONDS` does both. fal needs `FAL_KEY`.

## Added

### new:was-cue-202
A part for fal MUST be queued once under the same grant, budget and reference checks. Its request ID is stored, and nothing is ever queued a second time for it.

### new:was-cue-203
`cue sync` MUST leave a queued or running part `pending`, and fetch the result only when fal reports that it is complete. An unknown state or another request's ID is reported and changes nothing.

### new:was-cue-204
A result MUST be downloaded only over HTTPS from `fal.media` or one of its subdomains, without a redirect and without sending the key. Its size is limited, and it is checked like any other recording. Its charge stays open until it is reported.

### new:was-cue-219
If fal refuses the finished request with HTTP 400 or 422, the part MUST be `failed` with that status. Any other error leaves it `pending`, so that a later sync can collect it.

### new:was-cue-220
`cue sync` MUST keep collecting a fal part after its charge is settled, until its recording arrives or fal refuses it. A recording that arrives then is kept as a take and never replaces a selection. If fal reported the part complete but gave no usable result, and its charge is settled, a new order with a new grant MUST be able to send the request again.

### new:was-cue-221
If a provider accepted a queued request and the catalog couldn't store its ID, the ID MUST be kept and recovered in the same way, so the request is never sent again.

## Modified

## Removed

## Decisions

- The fal statuses `IN_QUEUE` and `IN_PROGRESS` both mean that a job is still queued.

## Notes
