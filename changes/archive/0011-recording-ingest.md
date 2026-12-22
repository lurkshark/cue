---
module: cue
phase: applied
run: 20261222T095615-94a950ecd65437787c2d2b17
---

## Motivation

Offline directors must work with real recordings without pretending a purchase took place.

## Interface

cue import take FILE --scene ID --job JOB --id TAKE; cue show take:TAKE; cue check SCENE. Use performance for dialogue, a sound cue ID for an isolated layer.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### CUE-028
Ingest MUST preserve original bytes and format by digest, return stable take identity, scene, job, source provenance and technical measurements, and keep playback possible after removal of the incoming file. Imported media MUST remain distinguishable from provider output and carry no invented request or cost.

### CUE-029
The first valid recording of a job MUST become its raw selection. A second ID MUST preserve the first and remain available without silently replacing it. Prevent ID collisions, missing scenes, mismatched jobs, drafts, silence and invalid audio from partially changing the catalog.

### CUE-030
check MUST distinguish missing selection, failed digest, failed decode and usable imported recording for each required job, exit nonzero on missing or damaged inputs and leave all originals intact. For absent audio, next offers the appropriate import command. Never silently substitute a different take.

## Modified

## Removed

## Decisions

- Take import and show expose `ref` as `take:ID`, `scene` as `scene:ID`, the bare `job`, `origin: "imported"`, the absolute incoming `source_path`, and the detected `format` (`wav` or `mp3`). They use the probe field names for technical measurements and leave provider, request, receipt, and cost fields absent or null. Invalid recordings reuse the probe diagnostics.

- Listen accepts a project-scoped `take:ID` in the existing file argument position, with the same window and format options. Playback resolves the retained source by its take identity and reports the original byte digest and source frame interval.

- The integrated strategy requires `performance` for the complete recording. The layered strategy requires `performance` and one recording for each `sfx`, `ambience`, and `music` cue. When both dialogue and sound jobs are missing in a scene, `next` offers `performance` first.

- Check reports `scene` and a `jobs` array even when a scene's audio fails verification. Each entry has `job`, `status` (`missing_selection`, `failed_digest`, `failed_decode`, or `usable`), and `take` when a raw take is selected. If a stored file cannot decode and also differs from the recorded digest, report `failed_decode`.

- Retrying a take ID with the same scene, job, and original bytes returns its existing metadata and the current project revision. The first source path remains the take's provenance.

- Recording jobs use the strategy frozen by setup. A layered sound cue named `performance` must be renamed to give the dialogue and the isolated sound distinct job IDs.

- An unavailable or unreadable original reports `failed_digest`. After every active recording job has a selection, `next` offers `check` for the first scene in playback order.

## Notes

- `CGO_ENABLED=0 go test -count=1 -v ./packages/cue/evals -run '^Test_CUE_0(28|29|30)_'` compiled and failed all six new tests. Both audio fixtures passed standalone playback before `import take` returned `USAGE`. `check` also returned `USAGE`, and help lacked the new commands and take references.
- `fireweed verify recording-ingest`, the CGO-disabled suite with CUE-028 through CUE-030 skipped, and the boundary hook passed with a writable Go build cache and `GOPROXY=off`. Fireweed reported existing case-count warnings for CUE-005, CUE-013, and CUE-018.
- The existing dispatcher supplies the fail-first baseline. Dispatch and guidance can land in `packages/cue/internal/entry/run.go` and `help.go`, with take playback in `listen.go` and `playback_handles.go`. Durable storage, selection, and check can land in a new disposable file under `packages/cue/internal/project/` alongside `catalog.go` and `scene_status.go`, using audio inspection in `packages/cue/internal/media/probe.go`.
- Implementation passed the full CGO-disabled `go test -count=1 ./...` suite, `fireweed verify recording-ingest`, and the Fireweed boundary hook with `GOPROXY=off`. Fireweed reported the same existing case-count warnings.
- An offline CLI smoke test covered concurrent imports sharing one original, identical retry, and handle recovery from another working directory after deleting the incoming recording. The recovered WAV matched the direct export byte for byte. Replacing the retained original with a symlink triggered `failed_digest` and stale handle recovery without producing an output file.
## Audit

No findings; checked CUE-028, CUE-029, CUE-030
## Provenance

- evals 2026-12-22T10:02:03.744954Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=179 failing=10 passing=168
- audit 2026-12-22T10:02:30.790198Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T10:11:31.705781Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=192 failing=0 passing=191

