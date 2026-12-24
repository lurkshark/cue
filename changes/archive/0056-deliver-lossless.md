---
audit_rounds: 1
module: cue
phase: applied
run: 20261222T224014-c1d606ea76ff3c91d50f31d7
---

## Motivation

A rendered preview should be easy to share deliberately while retaining proof of what was delivered.

## Interface

cue render program [--gain-db DB --peak-limit DBFS], cue export REF PATH, cue publish REF, cue show delivery:ID, project.program.master(profile).

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-139
Cue MUST apply explicit master gain and peak ceiling to the whole assembled stereo signal. Report pre/post peaks, gain, format, frame count and digest. Default leaves compliant PCM unchanged. Block overload, nonfinite samples or a ceiling violation with an actionable gain adjustment. No silent clipping or hidden normalization.

### CUE-140
Export MUST copy verified bytes to a new path without registering approval. Publish MUST register a committed current render with stable ID, media digest, settings and manifest. Refuse temporary, stale or corrupted results. Repeated publication of the same revision and settings MUST avoid duplicate facts.

## Modified

## Removed

## Decisions

- The mastering profile uses `gain_db` and `peak_limit_dbfs`, both defaulting to zero. The hosted method accepts these fields in a dictionary and returns a listenable Audio value.
- The render manifest adds `gain_db`, `peak_limit_dbfs`, `pre_peak` and `post_peak`. Peaks use linear sample amplitude. Chapter artifact exports are slices of the mastered WAV, and the chapter manifest still identifies the input scene renders.
- Mastering diagnostics identify `program`. Invalid settings, including a nonfinite gain multiplier, use `INVALID_MASTER_PROFILE`. Full-scale overload uses `MIX_OVERLOAD`, and a lower ceiling violation uses `MASTER_PEAK_LIMIT`.
- Publish and show return the delivery's `ref`, media `digest`, `settings` and full render `manifest`. Project `history` lists registered delivery references in order under `deliveries`. Equivalent numeric settings reuse the fact for the same revision, and distinct ceilings remain distinct even when the output bytes match.
- Publishing a private render uses `RENDER_NOT_PUBLISHABLE`, a stale program render uses `STALE_PROGRAM_RENDER`, and altered WAV bytes reuse `RENDER_STORE_FAILED`. These diagnostics identify the supplied render reference.
- Publication checks the saved project revision and assembly inputs. Masters from before delivery registration need a fresh render to publish because their references lack a retained mastering receipt.
- Outstanding active-scene issues or missing current scene approvals return `PUBLICATION_BLOCKED` with the render reference as the subject. An unknown delivery reference returns `DELIVERY_NOT_FOUND`.

## Notes

- The evals use synthetic stereo PCM through the retained facade and reject HTTP requests. They cover the assembled transition and tail, positive and negative master gain, an unchanged compliant WAV, hosted frame parity, unsafe profiles, fresh-path export, and delivery registration, retry and recovery.
- The focused CGO-disabled run compiled and failed at runtime in all five new evals. CUE-139 reached missing default measurements, `USAGE` for the mastering flags, and `SCRIPT_FAILED` for the missing hosted method. CUE-140 verified fresh export and reached `USAGE` for publication, including the temporary, stale and damaged render cases.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify deliver-lossless` passed the evals phase and accepted fail-first evidence for both IDs. It reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060 and CUE-117.
- Implementation can extend the writable `packages/cue/internal/entry/program.go`, `run.go` and `help.go` for CLI calls and `internal/hosted/program.go` and `registry.go` for hosted access. The writable `internal/project/program_artifact.go`, `program_pcm.go`, `program.go` and `mix_artifact.go` contain the assembly, retained media and verified export paths. Delivery storage can use a disposable project file and the existing catalog transactions. The retained facade compiles without a stub.
- The audit follow-up requires gain correction in the structured hint for CLI NaN gain, CLI gain multiplier overflow, and hosted infinite gain. Overload and peak ceiling rejections also require gain correction. The eval accepts guidance to reduce gain or choose a usable setting without requiring exact wording and checks that rejection preserves the last render.
- The focused CGO-disabled rerun compiled and failed at runtime for both IDs. The nonfinite CLI cases returned `USAGE` and the hosted case returned `SCRIPT_FAILED`, both without gain correction. Publication still returned `USAGE`. `CGO_ENABLED=0 GOPROXY=off fireweed verify deliver-lossless` passed again in evals with the same five B02 warnings.
- All five CUE-139 and CUE-140 evals passed with `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(139|140)_' -count=1` after implementation. Supplementary offline facade checks exercised the publication approval and issue gates, signed-zero retries, and publication of an earlier render from the current revision. The CLI help and hosted API registry expose the new entry points.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify deliver-lossless` passed in the implementation phase. It reported the existing B02 warnings for CUE-005, CUE-013, CUE-018, CUE-060 and CUE-117.
## Audit

No findings; checked CUE-139, CUE-140
## Provenance

- evals 2026-12-22T22:47:39.854141Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=921 failing=11 passing=910
- audit 2026-12-22T22:48:28.692058Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-22T22:53:31.546815Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=923 failing=13 passing=910
- audit 2026-12-22T22:53:58.557802Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T23:03:56.456913Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=923 failing=0 passing=923

