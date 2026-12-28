---
module: providers
phase: applied
run: 20261228T004026-f33e9fb2d22f5a593fd5e14c
---

## Motivation

Cue talks to two speech providers, and their APIs change more often than the rest of the product. The code that builds their requests and reads their replies is spread across six files inside `cue`. A worker who changes one request field has to load all of `cue`'s spec and Decisions, about 210 KB.

SYSTEM.md lets a module take over a separable responsibility and names providers as one. This change adds that module. It knows how to build a request, send it once and read the reply. It knows nothing about projects, quotes, budgets or retained jobs. The next change makes `cue` use it.

## Interface

A caller describes a speech request by provider, model, supplier, prompt or turns, and reference WAVs with their durations. The package returns the JSON body and, for fal, the endpoint path.

A client holds one provider's key and an HTTP transport, both supplied by the caller. It can order OpenRouter speech, enqueue a fal request, poll a fal request, look up an OpenRouter charge, and read either provider's current prices. The package also exports the supported model IDs and checks whether a fal request ID is well formed.

A failure carries a stable code and a message that names no project or command. It also carries the facts a caller needs to decide what to do next, as the specs below describe.

## Added

### PRV-001
An OpenRouter body MUST hold `model`, `input`, `response_format` set to `mp3`, and `provider.only` listing the chosen supplier alone. For Seed, `input` is the prompt, and `input_references` holds the reference WAVs in order as `input_audio` items. For Drama, `input` is the ordered turns, each with `voice` and `text`.

### PRV-002
A fal Seed body MUST hold `prompt`, `output_format` set to `mp3` and, when there are references, `audio_urls` with the WAVs in order. In both providers' bodies, a WAV is a base64 `data:audio/wav` URI.

### PRV-003
A fal request with more than six references, a reference outside 2 to 30 seconds, or a WAV over 15,000,000 bytes MUST return no body and an error. The error says which reference broke a limit, or that there were too many.

### PRV-004
OpenRouter accepts Seed from `bytedance` and Drama from `fish-audio`. fal accepts Seed from `bytedance`. Any other combination of provider, model and supplier MUST return an error and no body.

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
A failed charge lookup MUST say whether a later attempt could succeed: HTTP 404, 429, 500, 502, 503, 504, or a matching record whose cost is still absent or null. Separately, it MUST say whether the provider answered without a usable cost: HTTP 404, no record, or a matching record with an unusable cost. A record for another generation, repeated fields and malformed JSON are neither.

### PRV-015
A price lookup MUST return the current USD rate of each supported model at that provider, with its billing unit and the exact decimal the provider sent. OpenRouter Seed uses `pricing.completion` per second, and Drama uses `pricing.prompt` per character. fal Seed is per second or minute, as fal reports it.

### PRV-016
A price lookup MUST return no rates, with distinct codes for missing or rejected fal authentication, timeout, redirect, an unavailable service, a response over 1 MiB, a model the catalog doesn't list, and an invalid catalog. A model listed more than once, a negative price, another currency or another unit makes the catalog invalid.

## Modified

## Removed

## Decisions

fal's queue API is at `https://queue.fal.run/`.

If a fal reference has no name, a limit error identifies it by its position, starting at 1.

## Notes

This moves code that works today. Copy it from `packages/cue/internal`: `entry/openrouter_submit.go`, `entry/fal_queue.go`, `entry/provider_prices.go`, `fetchOpenRouterCost` and its helpers in `entry/spend_settlement.go`, `readProviderMP3` in `entry/provider_submission.go`, and the body encoders in `project/wire_job.go`. Leave the originals in place. The next change deletes them.

Keep every existing code and message, such as `OPENROUTER_TIMEOUT` and `FAL_INVALID_MEDIA_URL`, because `cue` reports them unchanged and its evals check them. Hints name `cue` commands, so they stay in `cue`. The one exception is the price hints that describe the provider's catalog. Return those with the failure.

The module doesn't check that audio is a playable MP3. `cue` does that when it stores the recording.

A scratch version moved this code into one internal package of about 870 lines behind a small `api.go`. With `cue` calling it, all 1,613 `cue` eval cases passed. In that version, one failure type held the code, message, HTTP status, generation ID and four flags: rejected, retryable, no usable cost and job completed.

The evals can use a fake `http.RoundTripper` and read the deadline from the request's context, so none has to wait for a real timeout.

The public facade exposes one client per provider, uses `time.Duration` for reference lengths and `json.Number` for exact rates, and returns a typed failure with exchange facts. Request building, request ID validation, speech, queue operations, charges and prices all have replaceable stubs in `packages/providers/internal/exchange/stub.go`.

Fail-first verification ran `CGO_ENABLED=0 go test -count=1 -json ./packages/providers/...` with a writable Go cache under `/tmp`. All 16 top-level evals, one per ID from PRV-001 through PRV-016, compiled and failed assertions against the provider stubs. Fixtures used only synthetic data and injected transports. `fireweed verify provider-exchanges` passed the eval phase checks with advisory case-count and eval-to-disposable-size warnings.

Implementation verification passed all 231 cases across the 16 provider evals with CGO disabled and dependency downloads disabled. `fireweed verify provider-exchanges` passed the impl checks with advisory case-count warnings. The repository-wide `go test -count=1 ./...` and provider `go vet ./packages/providers/...` also passed.

## Audit

No findings; checked PRV-001, PRV-002, PRV-003, PRV-004, PRV-005, PRV-006, PRV-007, PRV-008, PRV-009, PRV-010, PRV-011, PRV-012, PRV-013, PRV-014, PRV-015, PRV-016
## Provenance

- evals 2026-12-28T00:51:37.685090263Z agent=sh fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=231 failing=215 passing=16
- audit 2026-12-28T00:52:04.17465785Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-28T01:04:32.380130264Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=231 failing=0 passing=231

