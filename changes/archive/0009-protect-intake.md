---
module: cue
phase: applied
run: 20261222T035737-7b6a81fad3ebae590a03633f
---

## Motivation

Opening an inner production with a redirected or broken .cue directory can silently write a story to another production. The director needs an actionable failure at the damaged boundary.

## Interface

Use cue.Run with the project discovery rules of CUE-003 and CUE-004. Keep support for reaching a real production through a link to its root.

## Added

### CUE-027
When discovery or an explicit root encounters a symbolic link at .cue, including a dangling link, project commands MUST fail with nonzero exit and error.code INVALID_PROJECT. Preserve the link, linked production and enclosing production. An explicit root pointing to a valid production through a symlink to its root MUST still work.

### CUE-028
A marker containing an impossible intake sequence (brief without story, scene without a complete brief or take without scene), an invalid take digest or inconsistent listening evidence (wrong take, blank text or range outside the take) MUST fail with nonzero exit and error.code INVALID_PROJECT on next and writes. Preserve the marker and never fall through to another project.

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T03:58:05.731035Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=28 failing=2 passing=26
- audit 2026-12-22T03:58:13.395586Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T03:58:45.020783Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=28 failing=0 passing=28

## Audit

No findings; checked CUE-027, CUE-028
