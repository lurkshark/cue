---
module: cue
phase: applied
run: 20261222T233338-92936ac6ed36fe1926d9811d
---

## Motivation

A reusable room treatment should be discoverable by a new director without retyping a script.

## Interface

cue register @project/NAME, cue api recipes|libraries, cue show @project/NAME or @project/lib/NAME, cue run @project/NAME --arg KEY=VALUE. Use recipes/NAME.star and lib/NAME.star.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### CUE-144
Read a # cue JSON header with API version, description, capabilities and typed arguments. Resolve explicit project:lib/NAME.star imports. Registration MUST pin exact source and transitive digests. List and inspect without execution. Named runs keep the committed version until re-registration. Unregistered file runs use current files.

### CUE-145
Cue MUST validate required string, bool, int and number arguments with defaults and numeric ranges before calling the recipe. Treat argument values only as data. Reject repeated, extra, missing and incompatible parameters. Include the effective arguments and dependency identities in receipts and retry checks.

## Modified

## Removed

## Decisions

- The first line uses `# cue ` followed by a JSON object with integer `api_version` (currently `1`), `description`, `capabilities`, and an `arguments` map keyed by name. Each argument has `type` and may have `default`, `min`, or `max`. Without a default the argument is required, and numeric bounds are inclusive.
- Recipes read a global `args` dictionary. `--arg` splits at the first `=`, preserves string values verbatim, parses lowercase `true` and `false` as booleans, and binds `int` as a Starlark integer and `number` as a finite float. Invalid arguments return `INVALID_RECIPE_ARGUMENT` with the offending key in `error.subject`.
- `api recipes` lists registered recipes and `api libraries` lists current project library files, using `recipes` and `libraries` arrays of summaries with `ref` and `description`. `show` exposes metadata, `source` and its byte `digest`, with a pinned `dependencies` map from `project:lib/NAME.star` to byte digest for recipes.
- An apply receipt exposes `script_digest`, effective `arguments`, and the transitive `dependencies` map. Retries compare typed effective arguments, so argument order and explicitly passing a default leave request identity unchanged.

- Registration changes the named binding without advancing the production content revision. A named invocation reads the binding and its pins in the same catalog snapshot as its starting project state.
- The run program byte budget covers the entry script and each distinct imported library. Import traversal allows up to 128 nested libraries.

## Notes

- Six public-boundary evals use isolated project directories, the injected clock, and the offline transport. They cover nonexecuting discovery, exact CRLF and UTF-8 source pins, a transitive import, live file runs versus pinned named runs, failed re-registration, typed values and invalid inputs, and receipt identity across argument changes and re-registration.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(144|145)_' -count=1` compiled and all six new evals failed at runtime. CUE-144 reached `API_SYMBOL_NOT_FOUND` on recipe discovery and `USAGE` on registration. The CUE-145 cases reached the same missing registration prerequisite before they could exercise typed execution and retries.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify named-recipes` passed the evals phase with existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- Dispatch, inspection, argument parsing, and receipt integration can extend `packages/cue/internal/entry/run.go`, `help.go`, and `hosted.go`. Scoped execution and typed bindings can extend `packages/cue/internal/hosted/execute.go`, with registration and immutable dependency storage in disposable files under `packages/cue/internal/project/` alongside `catalog.go` and `run_commit.go`. The existing public facade compiles with no stub.
- Implementation uses a SQLite transaction to publish the named binding and digest-addressed source bytes together. Discovery reads headers without initializing scripts. Library initialization cannot stage edits or emit output, and recipe capabilities are checked at hosted operations alongside the existing apply authority.
- All six CUE-144 and CUE-145 public evals passed. An offline CLI smoke check exercised cyclic imports, symlink rejection, retained pins after a failed registration, library initialization guards, recipe edit capability, and exact integer bounds and retry identity above the float64 exact-integer range.
- `CGO_ENABLED=0 GOPROXY=off go test ./... -count=1` passed the full Go suite.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify named-recipes` passed the implementation phase with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.

## Audit

No findings; checked CUE-144, CUE-145
## Provenance

- evals 2026-12-22T23:40:31.535842Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=938 failing=6 passing=932
- audit 2026-12-22T23:40:54.513712Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T23:52:10.711631Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=954 failing=0 passing=954

