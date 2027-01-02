---
bases:
    PRV-004: 1aa76ad7
    PRV-010: 2fb7cb21
module: providers
---

## Motivation

A producer choosing fal needs the purchased track collected from its own queue. Looking it up under Seed can strand a paid recording.

## Interface

Expose a music request builder and model-aware fal polling in the providers facade. Keep the Seed call available. Take a supported model ID and request ID, never a caller-selected URL. Distinguish waiting, terminal rejection, completed without usable result and collection failure.

## Added

### new:fal-track-body
The fal builder MUST target `POST https://queue.fal.run/google/lyria-4` with JSON `prompt` of 1–5,000 characters after all direction is added, `output_format` of `mp3` by default or explicit `wav`, and safety checking enabled. Reject blank, overlong or unsupported fields, including a seed, before transport. Supply no voice, reference, separate duration field or caller endpoint.

### new:fal-track-result
A successful Lyria result MUST resolve `audio.url` or a string `audio` under identical fal media protections. Ignore optional lyrics. Reject duplicate or conflicting fields, absent audio and unsafe URLs. Never forward credentials to media or expose signed URLs in public results or errors. Keep completion evidence distinct from a failed download.

### new:fal-track-errors
A completed job with a provider error MUST report terminal failure with its safe status and request identity, without fetching audio. A malformed result after completion retains evidence of completion. A transient poll or download failure leaves collection possible. Respect cancellation and existing response limits.

## Modified

### PRV-004
The speech builder MUST accept Seed through OpenRouter with `seed` or `bytedance`, Drama with `fish-audio`, and fal Seed with `bytedance`. Refuse other speech combinations without a body. Separate music builders accept only `google/lyria-4` on supported routes. Never dispatch a music model through speech or a speech model through music.

### PRV-010
Polls MUST use the submitted model path, either `bytedance/seed-audio-1.5` or `google/lyria-4`, followed by `/requests/ID/status` on the authenticated queue host. Wait on IN_QUEUE or IN_PROGRESS. Fetch `/requests/ID` only after successful COMPLETED. Reject unknown models or states and mismatched IDs. Ignore returned alternate hosts.

## Removed

## Decisions

## Notes

See the [fal API](https://fal.ai/models/google/lyria-4/api) and [queue schema](https://fal.ai/api/openapi/queue/openapi.json?endpoint_id=google/lyria-4) checked January 2, 2027. The example and schema differ on the audio wrapper. No seed field has been confirmed for this endpoint. Accepting one needs provider documentation and a later change. Exercise both via injected transport, including wrong-model routes, terminal errors, redirects and the PRV-012 byte cap. Never issue a real order.
