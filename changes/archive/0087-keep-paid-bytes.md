---
audit_rounds: 1
bases:
    CUE-192: cde77308
module: cue
phase: applied
run: 20261227T003022-fd5465b31a45bfd1117ee869
---

## Motivation

A director pays for a recording once and must be able to use it. Today, if another command holds the catalog when the audio arrives, submit deletes the audio, and `cue recover` has nothing left to adopt. A usable MP3 sent with the wrong Content-Type is discarded too. The only way forward is to pay for the same line again.

## Interface

`cue submit QUOTE --grant ID` and `cue recover JOB` keep their arguments and next actions. `CATALOG_BUSY` is a new error code for a catalog that another process is holding. The existing catalog failure code remains for damage and access problems, because the agent responds differently: it retries the first and restores a backup for the second.

## Added

### CUE-213
When a complete, verified recording arrives but the catalog cannot record it, Cue MUST keep its exact bytes, and its generation ID or the absence of one, with the job across restarts. Submit still fails and names the job. Once the catalog is usable, `recover JOB` MUST make the recording ready without a network call or another hold.

### CUE-214
Recovery MUST reject a kept recording if its bytes, job or generation ID differ from what arrived, and leave the hold unchanged. A kept recording MUST NOT be playable, selected or reused before recovery succeeds.

### CUE-215
When another process holds the catalog past the wait, a refused command MUST change nothing and return `CATALOG_BUSY` with a hint to retry it. A damaged or inaccessible catalog MUST return a different code. If a provider has already responded, submit reports the delivery failure and points to recovery instead.

## Modified

### CUE-192
Persist a verified, nonsilent MP3 and receipt before marking ready. Judge a complete successful response by its decoded bytes, whatever its Content-Type. Reopen as a playable take or casting/test result with provenance. Preserve prior selections and all component decisions. A new scene with no prior selection uses its matching take. Other content, invalid bytes, redirects and interrupted responses MUST NOT become ready or overwrite earlier files.

## Removed

## Decisions

## Notes

CUE-196 and CUE-197 still apply. A receipt that was committed and later removed or altered must not be repaired from a kept copy, so drop the kept copy once the catalog has recorded the delivery.

A temporary SQLite trigger that rejects the delivery receipt reproduces the lost recording without waiting out the busy timeout. Use a real lock for the busy case. The "wrong content type" case in the CUE-192 eval changes from rejected to accepted.

Fail-first run with `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(192|213|214|215)_' -count=1 -v` used synthetic audio and an intercepted transport.

- CUE-192 returned `OPENROUTER_INVALID_AUDIO` for valid MP3 bytes with a wrong or absent Content-Type. The invalid, silent, redirected, and interrupted response cases passed.
- CUE-213 returned `RECORDING_RECOVERY_REQUIRED` in a fresh process after the receipt insert was refused, both with and without a generation ID.
- CUE-214 lost the MP3 before the audio substitution could be injected. The job and generation ID cases refused recovery while the evidence differed. Restoring the original values still returned `RECORDING_RECOVERY_REQUIRED`.
- CUE-215 returned `SOURCE_CATALOG_FAILED` for a real `SQLITE_BUSY`. The damaged and inaccessible catalog cases passed. When the lock followed the POST, submit reported the delivery failure and identified the recovery job. Recovery found no local receipt.

The full module run passed 499 top-level tests and reproduced the five expected failures above. The Fireweed boundary check passed.

Implementation locations are `packages/cue/internal/entry/provider_submission.go` for response reading, `packages/cue/internal/project/provider_delivery.go` for retention and recovery, and `packages/cue/internal/project/catalog.go` and `packages/cue/internal/entry/run.go` for catalog diagnostics. `packages/cue/internal/entry/openrouter_submit.go` handles the post-response delivery failure.

The CUE-213 audit follow-up checks the first `recover JOB` after a refused receipt in a fresh process with fake credentials and a counting transport. Both generation ID cases require zero requests and retain the existing hold check. An intercepted `prices openrouter` call verified that the subprocess guard reports an attempted request. The focused and full CGO-disabled runs reproduced the same five expected top-level failures. The full run passed 499 top-level tests, and the Fireweed boundary check passed.

Implementation keeps each verified submit response and its job-bound metadata on disk before opening the catalog write transaction. A committed catalog record prevents adoption from any copy left behind if cleanup is interrupted.

The focused CGO-disabled provider evals and full `CGO_ENABLED=0 fireweed verify changes/0087-keep-paid-bytes.md` passed. The evals used synthetic audio and intercepted transports.

## Provenance

- evals 2026-12-27T00:39:22.256436Z agent=fireweed-codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1395 failing=13 passing=1382
- audit 2026-12-27T00:43:21.534369Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-27T00:48:25.078755Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1395 failing=13 passing=1382
- audit 2026-12-27T00:48:54.128217Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T00:57:14.771925Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1395 failing=0 passing=1395

## Audit

No findings; checked CUE-192, CUE-213, CUE-214, CUE-215
