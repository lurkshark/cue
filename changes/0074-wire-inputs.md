---
module: cue
---

## Motivation

Provider delivery must be independently testable from creative prompting.

## Interface

cue compile SCENE --wire --out NEW.json. Inspect complete compiled jobs for the four presets and audition types. Use the wire contracts below as reproducible fixtures. Check the serialized export, including field types, omitted keys and actual reference bytes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### new:wire-inputs-openrouter
OpenRouter speech bodies MUST carry model, input, response_format mp3 and provider.only for upstream routing. Seed model bytedance-seed/seed-audio-1-5 uses a prompt string and input_references in cast order, type input_audio with input_audio.data as WAV data URI. Drama uses the ordered voice/text array. No unused references on sound or uncast jobs.

### new:wire-inputs-fal
fal Seed MUST use endpoint bytedance/seed-audio-1.5/text-to-audio, prompt, output_format mp3 and ordered audio_urls for permitted WAVs. Enforce at most six references, each 2–30 seconds and at most 15 MB. Reject incompatible models or adapters. Layered fal dialogue remains on OpenRouter.

## Modified

## Removed

## Decisions
