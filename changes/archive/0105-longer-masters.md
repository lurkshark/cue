---
module: cue
phase: applied
run: 20261227T081041-b47b845a6419e1ca2745b762
set:
    depends_on:
        - audio
---

## Motivation

A director can render a 45-second program to a loudness target from the CLI, yet the matching hosted master fails with a scratch limit error. The CLI also retains several full-length buffers despite having the program on disk. A script should be able to audition the same delivery it asks Cue to render.

## Interface

Keep the existing loudness profiles, CLI flags, reports, default limits and error codes. Use the audio module's streaming limiter for bounded processing. The CLI has a seekable spool, and the hosted master returns a working audio value.

## Added

### CUE-247
Under default host limits, project.program.master with a reachable loudness target MUST produce the same digest and frame count as render program on a 45-second stereo program, including when peaks need reduction. The corresponding program check MUST match the render. Target processing MUST respect lowered scratch limits and fail with LIMIT_EXCEEDED without committing a partial result when the required working audio cannot fit.

## Modified

## Removed

## Decisions

## Notes

Use synthetic 48 kHz audio. Compare the hosted and CLI outputs through public operations. Keep the regression practical on CI. The time and memory limits stay in force.

Use bounded processing for both paths, including repeated passes, with no extra full-program float buffers. Keep the original input available until the chosen pass succeeds. Account for live scratch and release it when done. Check for cancellation between blocks. Preserve the same gain, peak ceiling, reduction accounting, cache behavior and cold reproduction rules. Keep the command's temporary storage private and clean up on failure.

Fail-first evidence for CUE-247. `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_247_' -count=1 -v` built and ran the regression. Both CLI checks matched their renders at 2,160,000 frames. The −23 LUFS case needed no peak reduction, and the −16 LUFS case needed reduction. Both default-limit hosted calls failed with `LIMIT_EXCEEDED` naming `scratch_bytes` at `Program.master`. The 8 MiB apply case passed by rejecting the run and preserving the existing brief and revision. The existing CUE-237 through CUE-243 evals passed separately.

The shared target processing and pass scratch reservations are implementation-writable in `packages/cue/internal/project/program_loudness.go`. The CLI spool and its cleanup are in `packages/cue/internal/project/program_artifact.go`, and the hosted working audio path is in `packages/cue/internal/project/program_master.go` and `packages/cue/internal/media/master.go`. Hosted scratch bookkeeping is in `packages/cue/internal/hosted/audio.go`.

The CLI reuses a private output spool for each trial and adopts it after the target and ceiling checks pass. The hosted path reuses one PCM16 destination and releases the assembled input and per-pass scratch reservations.

The CUE-247 eval passed for both targets at 2,160,000 frames. Hosted masters matched CLI checks and renders, the exported peak-reduction excerpt matched the hosted audition, and the 8 MiB apply rolled back. CUE-237 through CUE-243 passed. Full `fireweed verify longer-masters` and `go vet ./...` passed with `CGO_ENABLED=0` and a writable temporary Go cache. Fireweed reported the existing eval-count warnings.

## Audit

No findings; checked CUE-247
## Provenance

- evals 2026-12-27T08:16:30.131012Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1556 failing=3 passing=1553
- audit 2026-12-27T08:17:00.18388Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T08:27:29.381707Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1556 failing=0 passing=1556

