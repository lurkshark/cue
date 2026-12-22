---
module: cue
---

## Motivation

The operator should be able to check remote rates without exposing a script.

## Interface

cue prices openrouter|fal. Use https://api.fal.ai/v1/models/pricing for fal. All service evals use RunWith and synthetic responses.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### new:provider-prices-lookup
For OpenRouter, Cue MUST issue only GET https://openrouter.ai/api/v1/models?output_modalities=speech and identify configured speech models and price units. For fal, call the v1 models pricing endpoint with encoded endpoint_id and Key authentication from FAL_KEY. Show provider rates apart from offline assumptions. Never send project text or samples.

### new:provider-prices-failure
Missing credentials for authenticated calls, invalid currency or units, absent model and malformed responses MUST yield actionable provider-specific diagnostics without disclosing secrets or mutating offline rates. Reject redirects and bound response bytes and wait time.

## Modified

## Removed

## Decisions
