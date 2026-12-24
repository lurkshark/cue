---
module: cue
phase: applied
run: 20261222T133520-38085fad84509b970935662f
---

## Motivation

The Tower director had to save a script by hand and build a comparison from long paths.

## Interface

cue takes SCENE [--keep NAME REF --reason TEXT | --compare REF:START_MS:END_MS ...] with page or export. current refers to the selected raw performance.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 7–10.

## Added

### CUE-066
List verified earlier and matching performances separately from auditions and sound jobs with stable short refs, provenance, availability and names. Keep MUST pin the recording, reason and matching script if available. Same name and content is idempotent. Reject conflicting reuse. Missing or corrupt sources MUST remain unavailable.

### CUE-067
Compare MUST accept independent times for each short ref or name, use the shared listening bridge, retain labels and support replay of a single name across processes. No implicit selection, approval or overwriting. Reject unknown or ambiguous references.

## Modified

## Removed

## Decisions

- `takes SCENE` accepts a bare scene ID or `scene:ID` and exposes `earlier`, `matching`, `auditions`, and `sound_jobs` arrays with the raw selection's short ref in `current`. Associate an imported performance with the scene document in effect at its first import and use that document's revision to classify it against the current script.
- Catalog rows expose `ref` as the scene-local short selector, `take` as the retained take reference, `digest`, `origin`, `source_path`, `available`, and `scene_revision` when known. The `names` array records each saved name and its reason, and `scene_revision` works with `cue show scene:ID --at REV` to recover the script.
- `--compare NAME` replays the full saved performance. Timed selectors keep their labels in the shared batch reel response, with compact pages via `--page N` and complete stereo export via `--out FILE`.
- `current` is reserved for the raw selection. A name and a short ref that identify different performances produce `AMBIGUOUS_PERFORMANCE_REF`, an unknown selector produces `PERFORMANCE_NOT_FOUND`, and both identify the selector in `error.subject`.
- Short refs use `t1`, `t2`, and so on in scene-local recording import order, including sound jobs. Saved names are case-sensitive and scene-local. Colons delimit comparison times and a leading `--` starts an option.
- A saved name is catalog metadata and preserves the project content revision. A retry reuses the binding when the retained take identity and exact reason match.

## Notes

- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_06[67]_' -count=1` ran five new evals and failed at the missing `takes` behavior. The CUE-066 catalog and CUE-067 `current:57:211` comparison reached the public command boundary and returned `USAGE`. The fixtures completed successfully.
- `GOPROXY=off CGO_ENABLED=0 fireweed verify named-performances` passed eval-phase verification. Fireweed reported existing case-count warnings for CUE-005, CUE-013, CUE-018, and CUE-060.
- `GOPROXY=off CGO_ENABLED=0 go test ./packages/cue/... -skip 'Test_CUE_06[67]_' -count=1` passed the existing module suite.
- Implementation can use the disposable `packages/cue/internal/entry/run.go` and `help.go` for dispatch and help, the batch and reel code in the same package for playback, and `packages/cue/internal/project/recording.go`, `catalog.go`, and `scene_store.go` for recording identity and historical scripts. New files under either internal package are writable during implementation.
- Implementation recovered the scene document at each recording's import revision from the existing catalog history. A saved name references that retained take and its recoverable script.
- All five named performance evals and `GOPROXY=off CGO_ENABLED=0 go test ./... -count=1` passed. Full `GOPROXY=off CGO_ENABLED=0 fireweed verify named-performances` passed in the implementation phase with the existing case-count warnings.
- An offline CLI smoke check covered an empty catalog, concurrent claims of one name, an exact retry, and full replay through fractional EOF from a fresh process.
## Audit

No findings; checked CUE-066, CUE-067
## Provenance

- evals 2026-12-22T13:41:39.116951Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=429 failing=5 passing=420
- audit 2026-12-22T13:42:06.07845Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T13:47:27.813777Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=429 failing=0 passing=425

