---
bases:
    PRV-015: d85a0f82
module: providers
---

## Motivation

Lyria charges per song. Interpreting its zero token prices as free audio would give a producer an incorrect budget.

## Interface

Expose model-specific price lookup for `google/lyria-4` at OpenRouter and fal. Keep ordinary speech price lookups usable without a music catalog. Use the existing Rate and failure semantics. A rate lookup is independent of generation and settlement.

## Added

### new:music-catalog
OpenRouter MUST read the audio catalog for Lyria using `output_modalities=audio` without a key. fal must request `endpoint_id=google/lyria-4` from its authenticated pricing API. Never send project inputs. Missing, ambiguous, negative, incompatible or unauthenticated prices return a distinct applicable PRV-016 failure with no fabricated rate.

## Modified

### PRV-015
A lookup MUST return requested supported models' exact USD decimal rates and billing units. OpenRouter Seed uses `pricing.completion` per second and Drama `pricing.prompt` per character. fal Seed uses reported seconds or minutes. For Lyria 4 read OpenRouter `pricing.request` or fal's documented per-track unit price. An unverified unit fails as invalid under PRV-016. Report the unit as `track`. Never use prompt or completion token rates for music.

## Removed

## Decisions

## Notes

Public listings checked January 2, 2027. The [OpenRouter catalog](https://openrouter.ai/api/v1/models/google/lyria-4/endpoints) lists pricing.request 0.1 with zero token rates. The [fal API](https://fal.ai/models/google/lyria-4/api) quotes $0.10 per track regardless of format. Verify the exact fal unit spelling from provider documentation or a separately supplied sanitized pricing example before accepting it. Until then a fal Lyria lookup returns no rate and the invalid catalog code of PRV-016, distinct from its unavailable service code. Keep the historical estimate, imports, other quotes and ordinary settlement independent. Do not guess a unit or require a real key for evals. Test zero, malformed and missing prices against correct speech prices.
