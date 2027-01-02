---
module: providers
---

## Motivation

OpenRouter requires streaming for music, even when the whole song arrives in one event. A truncated response must not pass for a completed song or lose evidence needed to settle a charge.

## Interface

Expose an OpenRouter music client call taking the frozen music body from the builder. Return complete audio, generation identity when available and structured failure evidence. Keep the speech endpoint and its response rules intact.

## Added

### new:openrouter-track-exchange
The client MUST send the frozen body once to `https://openrouter.ai/api/v1/chat/completions` using the OpenRouter bearer credential and injected transport. Refuse redirects, missing or malformed credentials, partial HTTP responses and retries. Honor caller cancellation and a ten-minute deadline through the last byte. Take the generation ID from `X-Generation-Id` or SSE `id`. Preserve valid evidence across errors. Reject conflicting or credential-bearing IDs without returning an ambiguous ID.

### new:track-stream
The client MUST read `text/event-stream` across arbitrary read boundaries through `[DONE]`, even after `finish_reason: "stop"`. Decode ordered base64 `choices[0].delta.audio.data` values into original MP3 bytes. Ignore comments, text, reasoning and usage. Bound events and total input while accommodating multi-megabyte metadata and 64 MiB of decoded audio across one or more events. Return no audio on malformed data, stream errors, unsuccessful finish, missing `[DONE]`, empty audio or excess size.

### new:track-failures
The public failure MUST distinguish rejected HTTP requests with status, authentication failures before sending, timeouts, interrupted or invalid responses and excess size. Return safe generation evidence without prompts, credentials or partial media. A usage event alone cannot establish a recorded result.

## Modified

## Removed

## Decisions

## Notes

On January 2, 2027, two [Lyria 4](https://openrouter.ai/google/lyria-4) requests via Google AI Studio without an `audio` object returned HTTP 200 SSE. Both contained keepalive comments, text, a large `reasoning_details` event, one audio event, a stop event, a second stop with usage, then `[DONE]`. Each audio field decoded to a complete 48 kHz stereo MP3 at 192 kb/s. These notes have no generation time for either request. The deadline is deliberately longer than the two minutes for speech because a track can last five minutes and a timeout can lose audio that was charged. Use an injected clock or transport to test it.

Do not interpret these bytes as the PCM16 described in the [general audio guide](https://openrouter.ai/docs/guides/overview/multimodal/audio.md) or require those exact audio parameters.

The longer response contained a 3,109,727-byte metadata JSON payload and a 5,779,916-byte audio JSON payload. Exercise both sizes with synthetic data. Go's default `bufio.Scanner` token limit is too small. Split HTTP reads inside event delimiters and base64 values. Neither response demonstrated multiple audio events. Separately test independently padded values and a continuous base64 value split across events, checking the exact reconstructed bytes. Include a late error, EOF after stop but before `[DONE]`, matching IDs, header-only and event-only IDs, conflicting evidence and a complete response without an ID. Use injected transport only, with no real keys, live generation or recorded responses.
