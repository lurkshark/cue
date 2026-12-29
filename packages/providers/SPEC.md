---
depends_on: []
id_prefix: PRV
name: providers
---

# providers

Speech provider requests and replies. It knows no project, quote, budget or command.

## Specs

### PRV-001
An OpenRouter body MUST hold `model`, `input`, `response_format` set to `mp3`, and `provider.only` listing the chosen supplier alone. For Seed, `input` is the prompt, and `input_references` holds the reference WAVs in order as `input_audio` items. For Drama, `input` is the ordered turns, each with `voice` and `text`.

### PRV-002
A fal Seed body MUST hold `prompt`, `output_format` set to `mp3` and, when there are references, `audio_urls` with the WAVs in order. In both providers' bodies, a WAV is a base64 `data:audio/wav` URI.

### PRV-003
A fal request with more than six references, a reference outside 2 to 30 seconds, or a WAV over 15,000,000 bytes MUST return no body and an error. The error carries the position of the first reference that broke a limit, starting at 1, or no position if there were too many. If the caller named that reference, the message includes the name.

### PRV-004
OpenRouter accepts Seed from `seed` or `bytedance` and Drama from `fish-audio`. fal accepts Seed from `bytedance`. Any other combination of provider, model and supplier MUST return an error and no body.

### PRV-005
The client MUST send each request once through the supplied transport, without retrying or following a redirect. A deadline covers the call through its last body byte: two minutes for speech and fal calls, five seconds for charges and prices. A caller's earlier deadline or cancellation still applies.

### PRV-006
The key MUST go only to its own provider's API hosts, as `Bearer` for OpenRouter and `Key` for fal. OpenRouter price requests and fal media downloads carry no key. No failure may contain it. A speech, fal or charge call with a missing or malformed key returns an authentication failure without sending a request.

### PRV-007
A speech order MUST post the given body to `https://openrouter.ai/api/v1/audio/speech` and return the response bytes unchanged, with the `X-Generation-Id` header value when there is one. A blank ID, conflicting IDs or an ID that contains the key is a failure.

### PRV-008
A failed speech order MUST return no audio and a distinct code for rejected authentication, another error status, timeout, no connection, redirect, invalid generation ID, partial content, an incomplete body and a body over 64 MiB. It carries the HTTP status and valid generation ID if a response arrived, and marks a 4xx or 5xx as rejected. The caller needs both to reconcile a possible charge.

### PRV-009
Enqueueing MUST post the body over HTTPS to the request's path on fal's queue API and return the `request_id`. A valid ID has 1 to 256 ASCII letters, digits, underscores or hyphens and doesn't contain the key. A failure carries the HTTP status if a response arrived, and marks a 4xx or 5xx as rejected.

### PRV-010
A poll MUST read `bytedance/seed-audio-1.5/requests/ID/status` on the same API and return "still waiting" for `IN_QUEUE` or `IN_PROGRESS`. Only `COMPLETED` leads to the result request at the same path without `/status`. An unknown state, or a status or result that names a different request, is a failure.

### PRV-011
If a completed job's result request gets a response without a usable audio URL, the failure MUST say the job had completed and carry the HTTP status. Failures while checking status or downloading audio don't say so, because the caller can poll again. fal JSON over 1 MiB or with a repeated field is a failure.

### PRV-012
The client MUST download audio only from an HTTPS URL on `fal.media` or a subdomain, with no credentials or port. It returns the complete response bytes. Partial content, an incomplete body, or a body over 64 MiB is a failure, even when the response declares no length.

### PRV-013
A charge lookup MUST read `https://openrouter.ai/api/v1/generation` for one generation ID and return its `total_cost` in whole millionths of a dollar, rounded up. The cost is a JSON number or a string in JSON number syntax. Zero is a valid charge. A negative cost, or one that overflows a signed 64-bit integer, isn't.

### PRV-014
A failed charge lookup MUST say whether a later attempt could succeed: HTTP 404, 429, 500, 502, 503, 504, or a matching record whose cost is still absent or null. Separately, it MUST say whether the provider answered without a usable cost: HTTP 404, no record, or a matching record with an unusable cost. HTTP 404 counts only if its whole body arrives within the usual limits. A record for another generation, repeated fields and malformed JSON are neither.

### PRV-015
A price lookup MUST return the current USD rate of each supported model at that provider, with its billing unit and the exact decimal the provider sent. OpenRouter Seed uses `pricing.completion` per second, and Drama uses `pricing.prompt` per character. fal Seed is per second or minute, as fal reports it.

### PRV-016
A price lookup MUST return no rates, with distinct codes for missing or rejected fal authentication, timeout, redirect, an unavailable service, a response over 1 MiB, a model the catalog doesn't list, and an invalid catalog. A model listed more than once, a negative price, another currency or another unit makes the catalog invalid.

### PRV-017
An OpenRouter Seed request with more than three references MUST return no body and an error with no reference position. Its code is the one a fal request with too many references returns. Three references are accepted.

### PRV-018
A caller MUST be able to look up the most references a provider and model accept without building a request. The answer is three for Seed on OpenRouter, six for Seed on fal and zero for anything else.

### PRV-019
When OpenRouter rejects a speech order with a 4xx or 5xx and a JSON body, the failure MUST carry the text of `error.message` as its reason. The reason is one line of printable text with at most 300 characters. The code, message, HTTP status, generation ID and rejected mark stay as they are without it.

### PRV-020
If the error body is missing, malformed, interrupted, over 1 MiB or has no text in `error.message`, the failure MUST have an empty reason and otherwise stay the same. A message that contains the API key also gives an empty reason, even if the key is past the 300-character limit.

## Decisions

- provider-exchanges: fal's queue API is at `https://queue.fal.run/`.

- openrouter-seed-facts: openrouter-seed-facts: OpenRouter Seed keeps accepting `bytedance` so that requests saved with it still produce the same body. OpenRouter itself no longer routes it.

- openrouter-seed-facts: openrouter-seed-facts: The reason comes only from `error.message`. fal failures carry no reason until its error format has been checked.

- openrouter-seed-facts: openrouter-seed-facts: A reason can quote a few words of the prompt. The project already stores the full prompt, and the quoted words can show which line was refused. OpenRouter says it removes audio data from these messages.
