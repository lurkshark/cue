---
module: cue
phase: applied
run: 20261222T075701-fdb6a3983250e3de85d2d94c
---

## Motivation

A director must find the intended drama even in the middle of intake.

## Interface

cue init PATH, cue [--project DIR] next. Invoke through Run with independent calls and temporary working directories.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### CUE-001
init MUST create the named root and a versioned .cue/project.json marker, return distinct stable project and revision strings, then next MUST return those identities, stage source and guidance to import a story on every reopen. Refuse to overwrite an existing project or nonempty unrelated folder with PROJECT_EXISTS.

### CUE-002
next MUST find the closest marker from the physical caller directory upward, even during intake. An explicit project overrides discovery and names only that exact root. Missing markers return NO_PROJECT and an override example without creating anything.

### CUE-003
A corrupt, unreadable or symlinked marker or linked .cue directory MUST return INVALID_PROJECT without falling through or changing either project. Resolving a symlink to a valid project root itself is allowed.

## Modified

## Removed

## Decisions

- `init` accepts an existing empty directory and creates missing parent directories. Marker format version 1 stores opaque project and revision IDs.
- The `init` response gives a `next` invocation using the caller's destination path. At source intake, `next` describes the story import task in prose.

## Notes

- The CGO-disabled module evals compiled and ran through `cue.Run`. Fail-first evidence came from `Test_CUE_001_InitAndReopen`, `Test_CUE_002_MissingProjectDoesNotCreateState`, and `Test_CUE_003_CorruptMarkerWithNoEnclosingProduction`. The stub returned exit status 2 with empty stdout for each command.
- `fireweed verify production-root` accepted the fail-first results for all three IDs. It reported a nonblocking B03 warning for the eval-to-disposable line ratio against the initial 14-line stub.
- The implementation phase can replace `packages/cue/internal/entry/run.go` for initialization, project resolution, and marker validation. Fireweed also permits new code under `packages/cue/internal/`.
- Full `fireweed verify production-root` and all 13 cases in the CGO-disabled Go test run passed using a writable temporary build cache with module downloads disabled.
- A CLI smoke check confirmed help works with a missing project, eight concurrent initializations produced one marker and seven `PROJECT_EXISTS` responses, and reopening returned the saved identities.
## Audit

No findings; checked CUE-001, CUE-002, CUE-003
## Provenance

- evals 2026-12-22T08:02:08.372486Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=13 failing=13 passing=0
- audit 2026-12-22T08:02:33.207672Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T08:07:13.817597Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=13 failing=0 passing=13

