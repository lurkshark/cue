---
module: cue
phase: applied
run: 20261223T055213-5a7a33999ac900e6af2ad9ba
---

## Motivation

Provider delivery must be independently testable from creative prompting.

## Interface

cue compile SCENE --wire --out NEW.json. Inspect complete compiled jobs for the four presets and audition types. Use the wire contracts below as reproducible fixtures. Check the serialized export, including field types, omitted keys and actual reference bytes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### CUE-184
OpenRouter speech bodies MUST carry model, input, response_format mp3 and provider.only for upstream routing. Seed model bytedance-seed/seed-audio-1-5 uses a prompt string and input_references in cast order, type input_audio with input_audio.data as WAV data URI. Drama uses the ordered voice/text array. No unused references on sound or uncast jobs.

### CUE-185
fal Seed MUST use endpoint bytedance/seed-audio-1.5/text-to-audio, prompt, output_format mp3 and ordered audio_urls for permitted WAVs. Enforce at most six references, each 2–30 seconds and at most 15 MB. Reject incompatible models or adapters. Layered fal dialogue remains on OpenRouter.

## Modified

## Removed

## Decisions

- The wire file retains project and revision identities and the ordered `jobs` array. Each job has `job`, `request_digest`, `via`, and a JSON object in `body`. fal jobs also carry the endpoint in `endpoint`.
- `cue compile QUOTE --wire --out NEW.json` uses the existing quote ID to export one frozen casting audition or pronunciation test job.
- fal `audio_urls` embeds each permitted WAV as an `audio/wav` base64 data URI. The 15 MB limit measures 15,000,000 raw WAV bytes, including the container.
- Quote expiry governs submission eligibility. A local wire export can inspect frozen inputs after expiry and requires the pinned pronunciation WAV to match the voice's current generation permission.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_18[45]_' -count=1 -v` built and reproduced fail-first evidence for both IDs. All four presets and both audition types on each provider reached `compile --wire` after their creative inputs were available and received `USAGE`. The fal count, duration, and byte-limit cases also reached the missing wire path. Existing strategy validation passed the incompatible fal model and Drama adapter checks.
- Fixtures use a fixed clock, an injected transport that rejects HTTP, and synthetic WAVs. The size cases use a valid ancillary RIFF chunk and a matching retained digest so the byte ceiling is exercised independently of duration. Ordinary attachments normalize 30 seconds of 48 kHz stereo PCM16 to less than 15 MB.
- Both IDs can extend the implementation-writable dispatch, help, and export paths in `packages/cue/internal/entry/run.go`, `compile.go`, `help.go`, and `packages/cue/internal/project/compile_export.go`. The latter can share verified model inputs from `compile_scene.go`, `generation_reference.go`, and `recording_quote_store.go` with a disposable wire encoder. The existing public boundary is sufficient and no stub is needed.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify wire-inputs` passed the evals phase with the final fixtures. Fireweed reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The focused CUE-184 and CUE-185 Go evals passed offline after implementation. They checked all four presets, both audition types on each route, serialized body keys and types, exact reference WAV bytes, and the fal count, duration, size, and route limits.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify wire-inputs` passed in the impl phase with the same existing B02 warnings. A separate `cue.RunWith` smoke check used a synthetic WAV, fixed clock, empty environment lookup, and a transport that panics on HTTP. It confirmed compile help, rejection of ordinary scene quotes, protection of an occupied destination, byte-identical export after quote expiry, and rejection after withdrawal until fresh permission was recorded.
## Audit

No findings; checked CUE-184, CUE-185
## Provenance

- evals 2026-12-23T06:05:27.538605Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1177 failing=19 passing=1153
- audit 2026-12-23T06:05:58.704148Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T06:11:31.758932Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1177 failing=0 passing=1172

