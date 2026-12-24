---
module: cue
phase: applied
run: 20261222T094448-ae2f529c6887973c08ef73ce
---

## Motivation

Some audio tools accept paths while others accept inline media. A small response must allow a later ranged fetch.

## Interface

cue listen HANDLE [START_MS END_MS] --out FILE, cue show HANDLE. Use a standalone file that exceeds the inline budget.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-026
A returned handle MUST remain usable on a later invocation through its stated lifetime. Show source digest, stage, time origin, length and expiry without media. A partial stereo export MUST equal the corresponding part of a full stereo export.

### CUE-027
After expiry or a source replacement, retrieving an unfrozen handle MUST fail with a specific expiry or stale-source recovery action rather than substituting different audio. Reject an arbitrary path masquerading as a handle and never overwrite a requested output.

## Modified

## Removed

## Decisions

- A standalone budget fallback returns an opaque `audio:` reference in `handle`, an `expires_at` Unix timestamp in integer milliseconds, and `next_args` that fetch the selected playback interval by handle into a fresh WAV using `<path>` as the destination placeholder. A handle expires when the supplied clock reaches `expires_at`.

- `show HANDLE` reports the file-byte SHA-256 as `digest`, the standalone `source` stage as `stage`, the source-clock start as `time_origin_ms`, the selected interval's rounded-up `duration_ms`, and the original `expires_at`. Handle export inherits the playback format, defaults to the entire selected interval, and interprets supplied half-open times relative to the start of that interval.

- Standalone file handles refer to unfrozen source bytes. Retrieval uses `AUDIO_HANDLE_EXPIRED` with guidance to obtain a new handle and `STALE_AUDIO_SOURCE` with guidance to restore the original source or select the intended file again. Malformed `audio:` references return `INVALID_AUDIO_HANDLE`.

- Standalone handles expire one hour after issuance and resolve through the same user cache on later invocations. An absolute `XDG_CACHE_HOME` overrides the platform's usual user cache directory.

- When a handle covers one part of a longer listen request, exporting the whole excerpt returns the original continuation.

## Notes

- The focused CGO-disabled eval run compiled and failed all five new tests across CUE-026 and CUE-027. The existing fallback returned `next_args` with the source filename and no handle. Forged handle references returned `NO_PROJECT` for `show` and `MEDIA_FILE_NOT_FOUND` for `listen`.
- `fireweed verify playback-handles`, the CGO-disabled suite with CUE-026 and CUE-027 skipped, and `go run .fireweed/hooks.go boundaries` passed with a writable Go build cache. A subprocess smoke check confirmed that the eval binary's child can call the public `RunWith` facade and emit a single JSON result.
- The implementation can update dispatch and help in `packages/cue/internal/entry/run.go` and `packages/cue/internal/entry/help.go`, issue and fetch handles through `packages/cue/internal/entry/listen.go` and a new disposable file under `internal/entry/`, and handle digest-bound ranged PCM export under `packages/cue/internal/media/`. Existing behavior supplies the fail-first baseline.
- `fireweed verify playback-handles` and the full CGO-disabled Go suite passed with a writable build cache and `GOPROXY=off`. Fireweed reported existing case-count warnings for CUE-005, CUE-013, and CUE-018.
- An offline CLI smoke check reopened compact and stereo handles from another directory, matched ranged PCM against full exports, followed each continuation, and verified stale-source diagnostics after source removal and recovery after restoration.
## Audit

No findings; checked CUE-026, CUE-027
## Provenance

- evals 2026-12-22T09:50:01.527527Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=169 failing=7 passing=161
- audit 2026-12-22T09:50:21.773099Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T09:56:14.970273Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=169 failing=0 passing=168

