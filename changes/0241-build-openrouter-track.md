---
bases:
    PRV-001: c8380bf2
module: providers
---

## Motivation

The producer needs to inspect the exact Lyria request before authorizing it. Cue's existing OpenRouter speech builder would attach the wrong fields and choose a speech route.

## Interface

Expose a pure music builder for OpenRouter in the providers facade. Given the model and a validated text prompt, return the JSON body and destination path. Leave the existing speech builder and its validations available.

## Added

### new:openrouter-track-body
The builder MUST target `/api/v1/chat/completions` with model `google/lyria-4`, a single user message containing the prompt, `"stream": true`, `"modalities": ["audio", "text"]`, and `"provider": {"only": ["google-ai-studio"], "allow_fallbacks": false}`. Use the route's default MP3 output. Omit the `audio` object, speech voice and format fields. Reject other suppliers, blank input, unsupported options and attachments.

## Modified

### PRV-001
An OpenRouter speech body MUST include `model`, `input`, `response_format` set to `mp3` and `provider.only` with the chosen supplier alone. Seed sends a prompt and ordered `input_references` with WAVs as `input_audio` items. Drama sends ordered `voice` and `text` turns. An OpenRouter music body uses chat messages instead and omits speech input and references.

## Removed

## Decisions

## Notes

The [model guide](https://openrouter.ai/google/lyria-4/llms.txt) lists streaming as optional for chat. A January 2, 2027 comparison on the [Google AI Studio route](https://openrouter.ai/api/v1/models/google/lyria-4/endpoints) returned HTTP 400 with `Audio output requires stream: true` for `stream: false` and HTTP 200 for the same audio request with `stream: true`. Compare the complete decoded JSON with a synthetic expected body and check that Seed speech is unchanged. Use no real key or generation.
