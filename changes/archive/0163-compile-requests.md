---
audit_rounds: 1
module: requests
phase: applied
run: 20261231T230735-5ab9ef6990a575ee274dd36d
set:
    depends_on:
        - providers
---

## Motivation

A finished scene, a cast and a strategy fully determine what is sent to a model and what it should cost. Keeping that calculation free of the project catalog makes it testable with plain values.

## Interface

Given a scene, its voices, the glossary readings and a strategy, the package returns the recording requests in order. Each has a job name, the provider and model, the text sent, the attached references, a digest and an estimated price with its basis. The package also holds the four built-in strategies and checks a strategy definition. It makes no network calls.

## Added

### REQ-006
An integrated scene MUST become one request that has the cast, a timeline in seconds, the timed effects, ambience and pauses, and every line in order exactly once with its direction. Music never appears.

### REQ-007
A layered scene MUST become one dialogue request of ordered voice and text pairs, and one request for each effect or ambience cue with its description and duration. Pauses and music are never requested.

### REQ-008
In an integrated request each speaking voice MUST have one reference slot, numbered by first line, with that voice's permitted generation clip. A voice without one blocks the request and is named, but the request still has its text and estimate. Listening samples are never attached.

### REQ-009
A scene with more speaking voices than its provider accepts MUST be blocked with the limit, the count and the voices, and still has an estimate. The limit is three for Seed on OpenRouter and six on fal. A layered scene has none. Voices are never dropped or merged.

### REQ-010
The digest MUST change when the model, the route, the text sent or the bytes of an attachment change. File paths, guidance, listening samples, summary order and other scenes don't affect it.

### REQ-011
Editing speech MUST leave the digests of sound requests alone, and changing one sound changes only its own request. A reading that doesn't change the spoken text changes nothing.

### REQ-012
A Seed performance MUST be estimated at 2,500 micros per second, from 500 ms per spoken word, 1,000 ms per line, pauses and effects, and at least to the end of the latest timed cue. A Seed sound is estimated by its requested duration alone.

### REQ-013
Layered dialogue MUST be estimated at 10 micros per UTF-8 byte of directed text, with acting tags included. Every price rounds up to a whole micro and states its basis.

### REQ-014
A strategy definition with a missing, repeated or unsupported placeholder, a mixed layout, or a provider, model and supplier that don't belong together MUST be refused with the field at fault. Guidance is kept as text and never sent to a model.

### REQ-015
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

- When a clip includes WAV bytes, compute its digest from those bytes. A clip supplied for planning with no WAV carries the verified lowercase SHA-256 and positive duration.

## Notes

Copy `compile_scene.go`, `drama_direction.go`, `seed_direction.go`, `seed_sound.go`, `wire_job.go`, the price calculation in `script_forecast.go` and the definitions in `strategy.go` from `packages/cue/internal/project`. The version 1 OpenRouter strategies aren't copied. Encoding the exact HTTP body stays in `providers`.

Public request evals cover REQ-006 through REQ-015 using caller-supplied values and synthetic PCM fixtures. The focused Go run compiled and executed all ten IDs with CGO disabled and both provider keys unset. Every ID failed against the disposable baseline in `packages/requests/internal/recording/stub.go`. The implementation can replace that stub and organize the compiler under `packages/requests/internal/recording`.

The compiler interface accepts a permitted canonical WAV or its previously verified digest and duration for planning. Only the permitted clip reaches compilation. Source paths and listening samples stay with the caller.

The REQ-010 eval varies a caller's listening WAV while keeping the permitted generation WAV fixed, then verifies that each listening WAV changes the digest when explicitly permitted. The focused offline REQ-010 run built successfully and both cases failed against the compiler stub with `request compilation is unavailable`.

The compiler now uses the shared spoken-reading renderer and the provider facade's reference counts. It renders and prices requests from caller-supplied values, including when a missing permitted clip, missing voice ID, or excess cast blocks a performance. The requests package tests and `fireweed verify --quick` passed with CGO disabled and both provider keys unset. Fireweed warned that the frozen REQ-014 and REQ-015 evals exceed its case-count recommendation.

## Provenance

- evals 2026-12-31T23:14:43.537517508Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=74 failing=63 passing=11
- audit 2026-12-31T23:15:11.881061758Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2026-12-31T23:17:12.143734039Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=75 failing=64 passing=11
- audit 2026-12-31T23:17:28.511325473Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T23:23:13.096921141Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=92 failing=0 passing=92

## Audit

No findings; checked REQ-006, REQ-007, REQ-008, REQ-009, REQ-010, REQ-011, REQ-012, REQ-013, REQ-014, REQ-015
