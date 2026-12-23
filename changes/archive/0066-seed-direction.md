---
module: cue
phase: applied
run: 20261223T030858-0f26e895739c13aafafb50fe
---

## Motivation

In Satampra the same actor could occupy a different reference slot in each scene.

## Interface

cue plan SCENE, cue prompts SCENE, cue compile SCENE --out NEW.json, production.compile(scene). Integrated Seed adapter.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### CUE-164
Cue MUST compile exactly one performance job for a ready integrated scene. Render recording constraints, numbered cast and seconds timeline, timed effects, ambience and pauses, and directed dialogue in cue order exactly once. Apply glossary only to speech. Keep music out. Reject ambiguous beat anchors, markup in canonical words and directions splitting a glossary phrase.

### CUE-165
Cue MUST assign @Audio1 onward in first-speaking order, each voice once with direction and verified permitted WAV. Recompute slots when speaker order changes. Missing, mismatched, silent or unpermitted references block compilation with the voice ID. Never attach a listening sample.

### CUE-166
Prompts MUST show model-facing text and ordered reference digests without audio data or agent coaching. Explicit compile export MUST include full model inputs, including the reference data. Provider envelopes are a separate concern. plan and hosted values MUST expose an equal stable request digest sensitive to model, route, exact prompt and audio bytes, independent of file location, summary order and guidance. Keep exports local and avoid overwrite.

## Modified

## Removed

## Decisions

- The CLI inspection receipts and compile file expose ordered `jobs` with bare `job` IDs. `plan` exposes `request_digest`. `prompts` exposes `prompt` and ordered `references` with `slot`, bare `voice`, and WAV `digest`.
- The compile file also includes `via`, `model`, and a base64 WAV `data` field on each reference. An occupied destination uses `EXPORT_EXISTS`.
- `production.compile(scene)` returns ordered request values. Each `request.summary()` exposes `job` and `request_digest`.
- For a turn with inline acting tags in its delivery, the delivery can supply the directed line and its spoken projection must match the canonical line. A delivery can also be a plain instruction for the whole turn.
- Explicit foreground beat starts that reverse cue order are ambiguous. An ambience bed may span foreground cues. An invalid beat or direction uses `INVALID_SEED_DIRECTION` with the affected cue ID.
- Missing generation eligibility uses `GENERATION_REFERENCE_REQUIRED`. Missing, mismatched, or silent retained media for an active binding uses `INVALID_GENERATION_REFERENCE`. Both identify the affected voice.

- Cues without explicit starts appear in order without inferred timestamps. Compiling a ready scene pinned to a layered strategy returns `COMPILE_STRATEGY_UNSUPPORTED` with the scene ID.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(164|165|166)_' -count=1 -v` built and executed all six new evals. The plan, prompt, and compile calls returned `USAGE` for valid fixtures and invalid variants. Hosted compilation returned `SCRIPT_FAILED` because `production` was undefined. This establishes fail-first evidence for all three IDs.
- Fixtures create project content and permissions through the retained boundary. An injected transport fails any HTTP attempt. The silent-media case changes a single retained binding after setup so the WAV is silent while still matching its recorded digest.
- The public strategy validator couples each supported Seed model to its route. The digest comparison changes that pair with identical prompt and audio controls. Separate cases change only whitespace or only audio bytes, and controls vary coaching, delivery entry order, and the attachment source path.
- The shared compiler and reference checks can live in disposable files under `packages/cue/internal/project/` alongside `strategy.go`, `glossary_match.go`, and `generation_reference.go`. The CLI commands can enter through `packages/cue/internal/entry/run.go` and `help.go` and reuse the project export writer. Hosted compilation can enter through `packages/cue/internal/hosted/execute.go` and `registry.go`. The existing `RunWith` facade needs no stub.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify seed-direction` passed evals verification with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The path and byte controls share the moved WAV. Its directory now lives for the full test so the replacement subtest can reach the public command.
- An offline CLI smoke check replaced a permitted WAV at the same source path. The replacement changed the request digest and preserved the prompt. The CLI plan, hosted request summary, and local export agreed on the updated digest.

## Audit

No findings; checked CUE-164, CUE-165, CUE-166
## Provenance

- evals 2026-12-23T03:11:21.701792Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1068 failing=16 passing=1050
- audit 2026-12-23T03:11:53.031257Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T03:13:21.021137Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1074 failing=0 passing=1072

