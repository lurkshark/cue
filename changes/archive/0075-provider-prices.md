---
module: cue
phase: applied
run: 20261223T061132-4e42ad125dba8c2bc2017aa6
---

## Motivation

The operator should be able to check remote rates without exposing a script.

## Interface

cue prices openrouter|fal. Use https://api.fal.ai/v1/models/pricing for fal. All service evals use RunWith and synthetic responses.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### CUE-186
For OpenRouter, Cue MUST issue only GET https://openrouter.ai/api/v1/models?output_modalities=speech and identify configured speech models and price units. For fal, call the v1 models pricing endpoint with encoded endpoint_id and Key authentication from FAL_KEY. Show provider rates apart from offline assumptions. Never send project text or samples.

### CUE-187
Missing credentials for authenticated calls, invalid currency or units, absent model and malformed responses MUST yield actionable provider-specific diagnostics without disclosing secrets or mutating offline rates. Reject redirects and bound response bytes and wait time.

## Modified

## Removed

## Decisions

- The lookup works without a project and uses the models supported by Cue's current strategy routes. The OpenRouter catalog request is anonymous even when `OPENROUTER_API_KEY` is set.
- The receipt identifies the `provider` and lists remote `rates` with `model` for OpenRouter or `endpoint_id` for fal, plus `currency`, `unit`, and `unit_price` in currency units. The separate `offline` object gives the historical `rate_preset`, `seed_micros_per_second`, and `drama_micros_per_utf8_byte`.
- OpenRouter's USD rates use Seed `pricing.completion` per output `second` and Drama `pricing.prompt` per input `character`. Accept fal Seed USD rates per `second` or `minute` and report the provider's billing unit.
- Pricing errors identify the provider in `error.subject`. Missing fal credentials point to `FAL_KEY`, and missing catalog entries identify the model or endpoint to check. A lookup reads at most 1 MiB of response data plus one byte to detect overflow, with a five-second deadline through the body read.
- Multiple catalog entries for the same configured model or endpoint return an ambiguity diagnostic.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_18[67]_' -count=1` compiled and produced fail-first evidence for both assigned IDs. CUE-186 received `USAGE` for OpenRouter and fal pricing and the help topic was unknown. CUE-187 returned `USAGE` for the simulated failure cases, which exercise credentials, invalid catalog data, redirects, oversized bodies, and timeouts. The historical script forecasts matched before and after the lookup attempts.
- The synthetic input shapes follow the [OpenRouter speech pricing documentation](https://openrouter.ai/docs/guides/overview/multimodal/tts#pricing) and [fal unit pricing documentation](https://fal.ai/docs/documentation/model-apis/pricing#unit-prices-by-endpoint). All amounts and credentials in the evals are synthetic.
- `packages/cue/internal/entry/run.go` and `help.go` are implementation-writable for both IDs. A disposable handler can use `RunWith`'s existing environment and transport parameters for catalog access and diagnostics. `packages/cue/internal/project/strategy.go` and `script_forecast.go` are writable sources for configured model IDs and historical rates. The retained facade already supplies the dependencies, so no stub is needed.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify provider-prices` passed the evals phase with the final fixtures. Fireweed reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_18[67]_' -count=1` passed both assigned IDs. The synthetic fixtures verified request shape, credential handling, redirect rejection, the response byte cap, the body-read deadline, and equivalent offline forecasts before and after lookups.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify provider-prices` passed the implementation phase with the same five existing B02 case-count warnings.
## Audit

No findings; checked CUE-186, CUE-187
## Provenance

- evals 2026-12-23T06:21:46.558563Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1199 failing=22 passing=1172
- audit 2026-12-23T06:22:18.037284Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T06:27:20.642916Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1199 failing=0 passing=1194

