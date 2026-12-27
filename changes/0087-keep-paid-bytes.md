---
bases:
    CUE-192: cde77308
module: cue
---

## Motivation

A director pays for a recording once and must be able to use it. Today, if another command holds the catalog when the audio arrives, submit deletes the audio, and `cue recover` has nothing left to adopt. A usable MP3 sent with the wrong Content-Type is discarded too. The only way forward is to pay for the same line again.

## Interface

`cue submit QUOTE --grant ID` and `cue recover JOB` keep their arguments and next actions. `CATALOG_BUSY` is a new error code for a catalog that another process is holding. The existing catalog failure code remains for damage and access problems, because the agent responds differently: it retries the first and restores a backup for the second.

## Added

### new:keep-paid-bytes
When a complete, verified recording arrives but the catalog cannot record it, Cue MUST keep its exact bytes, and its generation ID or the absence of one, with the job across restarts. Submit still fails and names the job. Once the catalog is usable, `recover JOB` MUST make the recording ready without a network call or another hold.

### new:check-kept-bytes
Recovery MUST reject a kept recording if its bytes, job or generation ID differ from what arrived, and leave the hold unchanged. A kept recording MUST NOT be playable, selected or reused before recovery succeeds.

### new:catalog-busy
When another process holds the catalog past the wait, a refused command MUST change nothing and return `CATALOG_BUSY` with a hint to retry it. A damaged or inaccessible catalog MUST return a different code. If a provider has already responded, submit reports the delivery failure and points to recovery instead.

## Modified

### CUE-192
Persist a verified, nonsilent MP3 and receipt before marking ready. Judge a complete successful response by its decoded bytes, whatever its Content-Type. Reopen as a playable take or casting/test result with provenance. Preserve prior selections and all component decisions. A new scene with no prior selection uses its matching take. Other content, invalid bytes, redirects and interrupted responses MUST NOT become ready or overwrite earlier files.

## Removed

## Decisions

## Notes

CUE-196 and CUE-197 still apply. A receipt that was committed and later removed or altered must not be repaired from a kept copy, so drop the kept copy once the catalog has recorded the delivery.

A temporary SQLite trigger that rejects the delivery receipt reproduces the lost recording without waiting out the busy timeout. Use a real lock for the busy case. The "wrong content type" case in the CUE-192 eval changes from rejected to accepted.
