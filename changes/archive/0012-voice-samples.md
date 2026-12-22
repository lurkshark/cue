---
module: cue
phase: applied
run: 20261222T101132-176c80c5c8a62cb9ec669a69
---

## Motivation

A listening sample for human comparison must never leak into a generation request.

## Interface

cue reference FILE --voice ID --purpose listening|generation; cue show voice:ID; cue compare VOICE. Explicit generation attachment requires --permit-generation.

Use cue reference --voice ID --withdraw-generation --base REV --reason TEXT. Test independent listening and generation permissions on the same bytes, then withdraw a generation-only sample. Show the reason and current eligibility after reopening.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-031
A voice MUST accept multiple ordered local listening samples without changing generation settings and return labeled playable comparisons with source digests. Include provider voice IDs and character notes only as metadata.

### CUE-032
Setting a generation reference MUST require explicit permission and a decodable nonsilent sample. Store an immutable WAV derived from the whole take with provenance, duration and digest. A rejected replacement preserves the earlier reference. Show exactly which reference is eligible to leave the project.

### CUE-033
At the current revision the producer MUST be able to withdraw generation permission without a replacement. Clear the active generation binding and record the reason. Preserve prior media, provenance and independent listening permissions. Reject stale attempts. Restoring eligibility requires fresh explicit permission. A withdrawn binding cannot fall back to another sample for generation.

## Modified

## Removed

## Decisions

- `compare VOICE` returns `ref`, the card's `character` and `fish_id` when present, and an ordered `clips` array. Each short listening clip has a distinct `label`, the incoming file's `source_digest`, and a playable WAV `audio_url`.

- `show voice:ID` reports a single nullable `generation_reference`. An eligible reference reports the absolute incoming `source_path`, original-byte `source_digest`, stored WAV `digest`, and `duration_ms` rounded up from the whole take. The stored attachment uses 48 kHz stereo PCM16 and a repeat attachment of the same bytes produces the same WAV digest.

- `show voice:ID` exposes recorded withdrawals in `generation_withdrawals` with the resulting project `revision`, producer `reason`, and previous attachment metadata in `reference`. Sample permissions advance the project revision when changed and preserve the voice card's document revision.

- An attachment without `--permit-generation` for generation returns `GENERATION_PERMISSION_REQUIRED`. Withdrawal at an outdated project revision returns `STALE_REFERENCE_BASE`. Audio decode errors reuse probe diagnostics and silence returns `SILENT_AUDIO`.

- Comparisons play the first 3500 ms of each retained local sample in compact mono, labeled with its attachment order and source filename. A voice with no listening samples returns an empty clips array.

- Reattaching the same listening bytes to a voice keeps their original position and provenance. Repeating an active generation attachment with identical provenance reuses the project revision, while attaching after a withdrawal records a fresh grant.

## Notes

- `CGO_ENABLED=0 go test -count=1 -v ./packages/cue/evals -run '^Test_CUE_0(31|32|33)_'` compiled and failed all four new tests. `reference` returned `USAGE` for listening and generation attachments, including the listening setup for CUE-033. `show voice:ID` lacked the generation eligibility field, and help lacked both command topics. The 24,048 ms synthetic MP3 fixture passed the standalone stereo playback check before the generation attachment failed.
- The CGO-disabled suite with CUE-031 through CUE-033 skipped, `fireweed verify voice-samples`, and `go run .fireweed/hooks.go boundaries` passed using a writable temporary `GOCACHE` and `GOPROXY=off`. Fireweed reported existing case-count warnings for CUE-005, CUE-013, and CUE-018.
- The current dispatcher supplies the fail-first behavior. Implementation can add dispatch and guidance in `packages/cue/internal/entry/run.go` and `help.go`, with a new disposable command file alongside `listen.go`. Storage and withdrawal can use a new disposable file alongside `packages/cue/internal/project/catalog.go` and `voice.go`. Whole-take WAV conversion can reuse and extend `packages/cue/internal/media/listen.go` and `probe.go`.
- All four voice-sample evals, the full CGO-disabled Go suite, and `fireweed verify voice-samples` passed with `GOPROXY=off`. Fireweed reported the existing case-count warnings for CUE-005, CUE-013, and CUE-018.
- An offline public-boundary check confirmed an empty comparison, revision reuse on repeated attachments, the fractional tail and duplicated mono channels in a 44.1 kHz source converted to 48 kHz stereo, and exactly one successful withdrawal when two callers supplied the same current base.
## Audit

No findings; checked CUE-031, CUE-032, CUE-033
## Provenance

- evals 2026-12-22T10:17:02.499017Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=196 failing=4 passing=191
- audit 2026-12-22T10:17:30.346859Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T10:25:10.235416Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=199 failing=0 passing=198

