---
bases:
    PRV-004: 30939ae2
module: providers
phase: applied
run: 20261229T232514-69609589c0798fc8bfd463ab
---

## Motivation

In a 23-scene production, a Seed audition ordered from OpenRouter came back as HTTP 404. OpenRouter now lists that model's supplier as `seed`, and this module only allows `bytedance`. The director had to send Cue's requests to OpenRouter outside Cue. Three scenes with four voices then failed, because OpenRouter takes at most three voice references and the module does not check. When OpenRouter explains a rejection, the module drops the explanation and keeps only the HTTP status.

## Interface

- `SpeechRequest.Supplier` can be `seed` for Seed on OpenRouter.
- `MaxReferences(provider, model string) int` gives the most references one request can carry. It is zero for a model that takes none and for an unsupported pair.
- `Failure.Reason` holds the provider's own explanation for a rejected speech order. It is empty when there is none to show.

## Added

### PRV-017
An OpenRouter Seed request with more than three references MUST return no body and an error with no reference position. Its code is the one a fal request with too many references returns. Three references are accepted.

### PRV-018
A caller MUST be able to look up the most references a provider and model accept without building a request. The answer is three for Seed on OpenRouter, six for Seed on fal and zero for anything else.

### PRV-019
When OpenRouter rejects a speech order with a 4xx or 5xx and a JSON body, the failure MUST carry the text of `error.message` as its reason. The reason is one line of printable text with at most 300 characters. The code, message, HTTP status, generation ID and rejected mark stay as they are without it.

### PRV-020
If the error body is missing, malformed, interrupted, over 1 MiB or has no text in `error.message`, the failure MUST have an empty reason and otherwise stay the same. A message that contains the API key also gives an empty reason, even if the key is past the 300-character limit.

## Modified

### PRV-004
OpenRouter accepts Seed from `seed` or `bytedance` and Drama from `fish-audio`. fal accepts Seed from `bytedance`. Any other combination of provider, model and supplier MUST return an error and no body.

## Removed

## Decisions

- openrouter-seed-facts: OpenRouter Seed keeps accepting `bytedance` so that requests saved with it still produce the same body. OpenRouter itself no longer routes it.
- openrouter-seed-facts: The reason comes only from `error.message`. fal failures carry no reason until its error format has been checked.
- openrouter-seed-facts: A reason can quote a few words of the prompt. The project already stores the full prompt, and the quoted words can show which line was refused. OpenRouter says it removes audio data from these messages.

## Notes

Covers the provider side of issues #22 and #24. The next three changes need it.

Checked on OpenRouter's public pages, without a key:

- `GET /api/v1/models/bytedance-seed/seed-audio-1-5/endpoints` lists one endpoint, with the tag `seed`. The tag for `fish-audio/drama-3` is still `fish-audio`.
- The text-to-speech guide says `input_references` takes one to three `input_audio` parts.
- The error guide gives the shape `{"error": {"code", "message", "metadata"}}`.

The supplier and limit checks are in `BuildSpeechRequest` in `internal/exchange/body.go`. `OrderSpeech` in `internal/exchange/openrouter.go` returns before it reads an error body. `readBoundedBody` already applies the deadline and a size limit. A slow error body must not turn a rejection into a timeout.
## Provenance

- evals 2026-12-29T23:26:30.608102212Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=245 failing=6 passing=239
- audit 2026-12-29T23:27:10.253505411Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-29T23:34:03.389202976Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1867 failing=0 passing=1867

## Audit

No findings; checked PRV-004, PRV-017, PRV-018, PRV-019, PRV-020
