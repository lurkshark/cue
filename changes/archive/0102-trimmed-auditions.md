---
module: cue
phase: applied
run: 20261227T071601-9f637edfff804aab8698fdf2
---

## Motivation

A director can attach a verified MP3 audition as a listening reference from the command line, yet applying the same assignment from a script reports STALE_AUDIO_SOURCE even when nothing changed. Encoder trim metadata must survive a catalog round trip without invalidating the take.

## Interface

Keep Voice.set_reference and the existing permission rules. Commit rechecks the retained take by value, including the presence and values of both trim fields.

## Added

### CUE-245
A script MUST be able to apply a listening reference and, with explicit generation permission and an eligible duration, a generation reference from an unchanged verified MP3 audition with encoder trim. Preserve the original digest and the trimmed audio. Missing generation permission MUST still give GENERATION_PERMISSION_REQUIRED and changed original bytes MUST still give STALE_AUDIO_SOURCE, leaving prior references intact.

## Modified

## Removed

## Decisions

## Notes

Use the offline casting helpers and encoded eval fixtures. A test can extend the synthetic signal with complete audio frames to reach an eligible duration. Avoid external encoders or services. Check the comparison of the staged Take with the one read from the catalog on apply.

- `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_245_' -count=1 -v` compiled and reproduced `STALE_AUDIO_SOURCE` at commit for an unchanged 24 kHz Xing listening audition and an unchanged 48 kHz Info generation audition with scoped permission. The rejection eval passed for missing permission and for bytes changed after staging. Both rejections preserved the prior listening and generation references and content revision.
- The existing CUE-179, CUE-180, CUE-232, and CUE-233 evals passed. A temporary Go test overlay using the existing CLI assignments also passed the new digest and PCM assertions for both fixtures. The recorded evals use hosted apply.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify trimmed-auditions --json` exited zero in the evals phase and accepted both expected failures. It reported existing B02 case-count warnings for other IDs. Verification used a temporary Go build cache because the default cache was inaccessible in the sandbox.
- The implementation can update `writeReferences` in the disposable `packages/cue/internal/project/audition_reference.go`. The staged and reread `Take` comparison currently compares the addresses of the trim fields, which are separately decoded from the catalog. The value comparison belongs in the disposable project code. The current implementation provides fail-first evidence without a stub.
- Hosted apply now compares the staged and reread takes by value, including the presence and values of both trim counts. Offline evals for CUE-179, CUE-180, CUE-232, CUE-233, and CUE-245 passed. Implementation-phase `CGO_ENABLED=0 GOPROXY=off fireweed verify trimmed-auditions --json` passed all 1,538 cases with six existing B02 case-count warnings.

## Audit

No findings; checked CUE-245
## Provenance

- evals 2026-12-27T07:24:16.328274Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1538 failing=2 passing=1536
- audit 2026-12-27T07:24:41.966069Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T07:30:52.51633Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1538 failing=0 passing=1538

