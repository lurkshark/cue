---
module: cue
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

### new:report-version
`cue version` and `cue --version` MUST print one JSON object with `product`, `version`, `build`, `os` and `arch`, and exit with status zero. They include `commit` when the program has one recorded.

### new:version-from-binary
These values MUST come only from the program itself. `build` is `release` when the program was built from an unmodified stable release tag, and `development` for anything else. When the program has no version recorded, `version` is `unknown`. The current directory, its Git repository and the network have no effect.

### new:version-anywhere
Both forms MUST work outside a project, in a broken project, and without a key, a network or a writable directory. They change no files. Any extra argument fails with `USAGE`.

### new:version-help
Root help MUST list `version`. `cue help version` says how to find which `cue` the shell runs, that `product` tells it apart from the CUE language, and that the version doesn't show whether a newer release exists.

## Modified

## Removed

## Decisions

- show-version: Cue uses the build information that Go already puts in the program. The release files need no change.

## Notes

Issue #58, apart from its smoke check on the packaged program. That is a direct edit to the release workflow after this change is released.

The published v0.2.0 program for Linux already contains the version `v0.2.0` and its commit. `debug.ReadBuildInfo` returns them as `Main.Version` and the `vcs.revision` setting. Other builds gave these values for `Main.Version`:

- A clean checkout without a tag gives a version such as `v0.0.0-20261230050736-4aec366046a4`.
- A checkout with local changes gives the same with `+dirty` at the end.
- `-buildvcs=false` gives `(devel)` and no commit. A test binary may have no version either.

Evals that call `RunWith` run inside a test binary, so they see a development build. For the release case, build the program from a temporary Git repository with a tag such as `v0.9.9`. Go ignores a tag of `v2` or higher here, because the module path has no version suffix.
