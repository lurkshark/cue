---
depends_on:
    - providers
id_prefix: REQ
name: requests
---

# requests

Turns a scene, its voices, the glossary and a strategy into exact recording requests with a digest and a price. It reads no project and sends nothing.

## Specs

### REQ-001
A term MUST match only as a whole word or phrase, with Unicode letters, next to punctuation and at the start or end of a line. Part of a longer word never matches, and neither does a plural or another form.

### REQ-002
A reading MUST replace every exact, case-sensitive match in the spoken text. Where two terms overlap, the longest wins. Script spelling and punctuation outside a match stay as they are.

### REQ-003
Acting directions inside a line MUST stay next to the words they belong to. A direction that falls inside a phrase with a reading fails with an error that names the phrase.

### REQ-004
Listing other spellings MUST return each spelling of the whole term that differs only in upper and lower case, once, in the order of the lines, with the lines that contain it.

### REQ-005
Taking a short phrase around one use of a term MUST return neighboring whole words that contain the use, no longer than the given number of words. If the term occurs more than once and no use is named, it fails and lists the uses.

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

## Decisions

- spoken-readings: Acting tags next to a matched phrase are preserved. A tag inside the phrase blocks the substitution on that line, and a reading with blocked lines can't be applied.

- spoken-readings: Apply readings to each line from left to right in one pass, using the longest match at each position. Inserted readings are verbatim and are never substituted again.

- spoken-readings: Never apply a reading to other spellings or capitalizations automatically, because `US` and `us` are different words.

- spoken-readings: A use identifies its zero-based input line and half-open UTF-8 byte range. An excerpt can select a use by its range in the supplied line.

- spoken-readings: When multiple case spellings first occur on the same line, list them in their order of appearance on that line.

- spoken-readings: If duplicate readings are supplied for the same exact term, use the first entry.

- spoken-readings: Excerpts try up to five neighboring words on each side, starting on the left. Count words in the source excerpt and keep substitutions intact at its edges.

- compile-requests: Built-in OpenRouter Seed strategies ask for the supplier `seed`. An isolated request for one line, used for auditions and tests, contains no scene sounds and no other prose.

- compile-requests: For a turn with inline acting tags in its delivery, the delivery can supply the directed line and its spoken projection must match the canonical line. A delivery can also be a plain instruction for the whole turn.

- compile-requests: Refuse explicit start times that reverse the order of foreground cues. An ambience bed may span foreground cues.

- compile-requests: Cues without explicit start times appear in the request in script order, with no inferred timestamps.

- compile-requests: A Drama request needs a provider voice ID for every speaking voice.

- compile-requests: Layered compilation returns the performance first, followed by sound jobs in cue order for cue kinds with a configured route.

- compile-requests: A Drama template receives bracketed card direction and bracketed whole-turn delivery. For inline delivery, the reading carries the acting tags and the delivery field is empty.

- compile-requests: The historical offline price for Seed is 2,500 micros per second of audio, for performances and isolated sounds. Drama is priced by UTF-8 bytes of input.

- compile-requests: Seed counts words with the transcript tokenizer after applying pronunciations and removing acting tags. Drama uses an empty card direction for a directed draft line whose voice is still unassigned.

- compile-requests: Casting uses the pinned Seed route when available. Layered strategies use their Seed effects or ambience route, and casting otherwise uses the bundled OpenRouter Seed route.

- compile-requests: The supplier is part of each request digest. Correct a supplier in a new strategy version, because changing it in place would mark finished recordings as changed.

- compile-requests: A scripted effect with no duration counts as 1,000 ms.

- compile-requests: A voice's generation clip is stored as 48 kHz stereo PCM16. Storing the same bytes again always gives the same digest, so request identity stays stable.

- compile-requests: When a clip includes WAV bytes, compute its digest from those bytes. A clip supplied for planning with no WAV carries the verified lowercase SHA-256 and positive duration.
