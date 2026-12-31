---
module: requests
set:
    depends_on:
        - providers
---

## Motivation

A finished scene, a cast and a strategy fully determine what is sent to a model and what it should cost. Keeping that calculation free of the project catalog makes it testable with plain values.

## Interface

Given a scene, its voices, the glossary readings and a strategy, the package returns the recording requests in order. Each has a job name, the provider and model, the text sent, the attached references, a digest and an estimated price with its basis. The package also holds the four built-in strategies and checks a strategy definition. It makes no network calls.

## Added

### new:integrated-scene
An integrated scene MUST become one request that has the cast, a timeline in seconds, the timed effects, ambience and pauses, and every line in order exactly once with its direction. Music never appears.

### new:layered-scene
A layered scene MUST become one dialogue request of ordered voice and text pairs, and one request for each effect or ambience cue with its description and duration. Pauses and music are never requested.

### new:references-in-order
In an integrated request each speaking voice MUST have one reference slot, numbered by first line, with that voice's permitted generation clip. A voice without one blocks the request and is named, but the request still has its text and estimate. Listening samples are never attached.

### new:too-many-voices
A scene with more speaking voices than its provider accepts MUST be blocked with the limit, the count and the voices, and still has an estimate. The limit is three for Seed on OpenRouter and six on fal. A layered scene has none. Voices are never dropped or merged.

### new:request-digest
The digest MUST change when the model, the route, the text sent or the bytes of an attachment change. File paths, guidance, listening samples, summary order and other scenes don't affect it.

### new:changed-jobs-only
Editing speech MUST leave the digests of sound requests alone, and changing one sound changes only its own request. A reading that doesn't change the spoken text changes nothing.

### new:seed-price
A Seed performance MUST be estimated at 2,500 micros per second, from 500 ms per spoken word, 1,000 ms per line, pauses and effects, and at least to the end of the latest timed cue. A Seed sound is estimated by its requested duration alone.

### new:drama-price
Layered dialogue MUST be estimated at 10 micros per UTF-8 byte of directed text, with acting tags included. Every price rounds up to a whole micro and states its basis.

### new:strategy-checks
A strategy definition with a missing, repeated or unsupported placeholder, a mixed layout, or a provider, model and supplier that don't belong together MUST be refused with the field at fault. Guidance is kept as text and never sent to a model.

### new:ambiguous-direction
Markup in spoken words, an acting tag that isn't allowed, or a pause that can't be placed on the timeline MUST block the request and name the cue.

## Modified

## Removed

## Decisions

- Built-in OpenRouter Seed strategies ask for the supplier `seed`. An isolated request for one line, used for auditions and tests, contains no scene sounds and no other prose.

- For a turn with inline acting tags in its delivery, the delivery can supply the directed line and its spoken projection must match the canonical line. A delivery can also be a plain instruction for the whole turn.

- Refuse explicit start times that reverse the order of foreground cues. An ambience bed may span foreground cues.

- Cues without explicit start times appear in the request in script order, with no inferred timestamps.

- A Drama request needs a provider voice ID for every speaking voice.

- Layered compilation returns the performance first, followed by sound jobs in cue order for cue kinds with a configured route.

- A Drama template receives bracketed card direction and bracketed whole-turn delivery. For inline delivery, the reading carries the acting tags and the delivery field is empty.

- The historical offline price for Seed is 2,500 micros per second of audio, for performances and isolated sounds. Drama is priced by UTF-8 bytes of input.

- Seed counts words with the transcript tokenizer after applying pronunciations and removing acting tags. Drama uses an empty card direction for a directed draft line whose voice is still unassigned.

- Casting uses the pinned Seed route when available. Layered strategies use their Seed effects or ambience route, and casting otherwise uses the bundled OpenRouter Seed route.

- The supplier is part of each request digest. Correct a supplier in a new strategy version, because changing it in place would mark finished recordings as changed.

- A scripted effect with no duration counts as 1,000 ms.

- A voice's generation clip is stored as 48 kHz stereo PCM16. Storing the same bytes again always gives the same digest, so request identity stays stable.

## Notes

Copy `compile_scene.go`, `drama_direction.go`, `seed_direction.go`, `seed_sound.go`, `wire_job.go`, the price calculation in `script_forecast.go` and the definitions in `strategy.go` from `packages/cue/internal/project`. The version 1 OpenRouter strategies aren't copied. Encoding the exact HTTP body stays in `providers`.
