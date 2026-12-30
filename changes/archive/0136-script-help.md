---
module: cue
phase: applied
run: 20261230T005509-26684bdcc23b6bc06e9c8fed
---

## Motivation

In a recent production, the director never opened Cue's scripting reference and wrote eight Python scripts around the command line. Cue has a scripting language that can query a whole production and preview edits. In root help it is one line in the middle of a long list, and nothing says to look at it before writing a separate program.

## Interface

`automation` in the output of `cue help` and `cue --help`, with a `description` and `examples`.

## Added

### CUE-300
Root help MUST include `automation` before its list of commands. It tells someone automating a production to try Cue's built-in Starlark scripting before writing a separate program. It says what a script can do, that `run` previews by default and `--apply` commits, and that a script can't place an order, grant spending or permission, or approve work.

### CUE-301
Its `examples` MUST include a complete read-only query over all scenes, the commands that list script operations and ready-made examples, and one run of a built-in recipe. The query works as written in any project. The reference commands work outside a project.

## Modified

## Removed

## Decisions

## Notes

Part of issue #27. The README part is a direct edit in the same pull request as this draft. Not included are a table of every scripting capability, which `cue api` already covers, and a list of built-in recipes outside a project, where `cue api recipes` returns `NO_PROJECT`.

Root help is built in `entry/help.go`. The query in the prototype was `cue eval '[s.id for s in project.scenes]'`, and the recipe was `cue run @builtin/review-joins --arg scene=01`. The existing help evals passed.
## Provenance

- evals 2026-12-30T01:00:12.482145635Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1664 failing=4 passing=1660
- audit 2026-12-30T01:00:37.371460845Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-30T01:04:41.620932175Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1664 failing=0 passing=1664

## Audit

No findings; checked CUE-300, CUE-301
