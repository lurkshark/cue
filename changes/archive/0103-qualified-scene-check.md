---
module: cue
phase: applied
run: 20261227T073053-a97f0810364dde9c02c93bf6
---

## Motivation

A director can name a scene program. Its recording check now opens the whole program instead, and next can send the listener to the wrong operation. The director must be able to check this scene even while another chapter is unfinished.

## Interface

Accept cue check scene:ID for a scene recording check. Keep check program for the program preview, check program --audit for delivery audits, and the existing bare scene IDs for ordinary recording checks. Explain the distinction in help.

## Added

### CUE-246
A qualified scene:ID passed to check MUST check that scene's recordings, including scene:program, with the same jobs, diagnostics and review actions as ordinary scene checks. Whenever Cue directs the caller to check the recordings of the scene named program, next_args MUST use scene:program. Bare check program MUST keep previewing the whole program, and check help must explain the two forms.

## Modified

## Removed

## Decisions

## Notes

Exercise both a playable and a missing recording. Follow the actual suggested arguments in a project whose first review is for scene:program. Keep existing bare-ID suggestions for ordinary scenes.

- Fail-first for CUE-246. `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_246_' -count=1 -v` compiled and ran. Both qualified scene IDs returned `INVALID_SCENE_ID` for the missing and playable fixtures. Following the first `scene:program` review's emitted `check program` arguments returned the two-chapter preview. Check help omitted the qualified form.
- The ordinary-scene handoff still opened its first review with a bare selector. The `check program` preview and `check program --audit` controls passed with a chapter named `program`.
- Existing evals for CUE-018, CUE-028 through CUE-030, CUE-034, CUE-036, CUE-129, CUE-207, CUE-208, CUE-211, CUE-212, and CUE-237 passed.
- The implementation can use `packages/cue/internal/entry/run.go` for scene selector dispatch and the recording check handoff, and `packages/cue/internal/entry/help.go` for the help entry.
- The CUE-246 evals passed for missing and playable recordings, the replayed review handoff, program preview and audit, and help. The targeted regression suite passed after retaining the existing `check SCENE` usage line alongside `check scene:ID`. Full `CGO_ENABLED=0 fireweed verify qualified-scene-check` passed with a writable Go build cache and reported existing eval case-count warnings.

## Audit

No findings; checked CUE-246
## Provenance

- evals 2026-12-27T07:37:28.188041Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1552 failing=11 passing=1541
- audit 2026-12-27T07:37:53.077027Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T07:47:49.667347Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1552 failing=0 passing=1552

