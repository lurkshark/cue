---
module: cue
phase: applied
run: 20261230T231942-3619a96cfaa1e14276e08913
---

## Motivation

A director was asked to use the latest stable Cue. `cue --version` returned a `USAGE` error, so the installed version could not be checked without running the installer again. It also matters that the CUE configuration language installs a program with the same name.

## Interface

`cue version` and `cue --version` return the same object.

- `product` is `lurkshark/cue`.
- `version` is the release tag, such as `v0.2.0`, or the version that Go recorded for a development build.
- `build` is `release` or `development`.
- `commit` is the full commit ID.
- `os` and `arch` are the platform the program was built for.

## Added

### CUE-325
`cue version` and `cue --version` MUST print one JSON object with `product`, `version`, `build`, `os` and `arch`, and exit with status zero. They include `commit` when the program has one recorded.

### CUE-326
These values MUST come only from the program itself. `build` is `release` when the program was built from an unmodified stable release tag, and `development` for anything else. When the program has no version recorded, `version` is `unknown`. The current directory, its Git repository and the network have no effect.

### CUE-327
Both forms MUST work outside a project, in a broken project, and without a key, a network or a writable directory. They change no files. Any extra argument fails with `USAGE`.

### CUE-328
Root help MUST list `version`. `cue help version` says how to find which `cue` the shell runs, that `product` tells it apart from the CUE language, and that the version doesn't show whether a newer release exists.

## Modified

## Removed

## Decisions

- show-version: Cue uses the build information that Go already puts in the program. The release files need no change.
- version-help: `cue version --help` takes the command-help route and agrees with `cue help version`. Extra arguments to the version-reporting forms fail with `USAGE`.

## Notes

Issue #58, apart from its smoke check on the packaged program. That is a direct edit to the release workflow after this change is released.

The published v0.2.0 program for Linux already contains the version `v0.2.0` and its commit. `debug.ReadBuildInfo` returns them as `Main.Version` and the `vcs.revision` setting. Other builds gave these values for `Main.Version`:

- A clean checkout without a tag gives a version such as `v0.0.0-20261230050736-4aec366046a4`.
- A checkout with local changes gives the same with `+dirty` at the end.
- `-buildvcs=false` gives `(devel)` and no commit. A test binary may have no version either.

Evals that call `RunWith` run inside a test binary, so they see a development build. For the release case, build the program from a temporary Git repository with a tag such as `v0.9.9`. Go ignores a tag of `v2` or higher here, because the module path has no version suffix.

The focused fail-first run used `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off GOSUMDB=off go test -count=1 -run '^Test_CUE_32[5-8]_' ./packages/cue/evals` and exited 1. All five build fixtures compiled successfully in the local Git repository.

- CUE-325 failed because both report forms returned `USAGE` with status 1 instead of the required version object.
- CUE-326 failed because the stable, dirty stable, untagged, prerelease, and unstamped executables all returned `USAGE` in both caller directories. The test checks the actual Go-recorded version and full Git commit where available. The prerelease has its own commit to avoid Go's cached pseudo-version for the earlier untagged revision.
- CUE-327 failed because neither form succeeded in the read-only non-project and broken-project fixtures with no credentials and an offline transport. The eval also checks `USAGE` for extra arguments and compares the directory contents and modes before and after each set of calls.
- CUE-328 failed because root help omitted `version` and command and topic help reported an unknown topic.

Implementation can add version reporting in `packages/cue/internal/entry/version.go`, dispatch and validate arguments in `packages/cue/internal/entry/run.go`, and register topic guidance in `packages/cue/internal/entry/help.go`. These files are in the disposable implementation zone.
## Audit

No findings; checked CUE-325, CUE-326, CUE-327, CUE-328
## Provenance

- evals 2026-12-30T23:27:11.549975553Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1733 failing=11 passing=1722
- audit 2026-12-30T23:27:34.987188402Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-30T23:31:47.062358698Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1733 failing=0 passing=1733

