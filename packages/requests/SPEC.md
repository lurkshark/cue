---
depends_on: []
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

## Decisions

- spoken-readings: Acting tags next to a matched phrase are preserved. A tag inside the phrase blocks the substitution on that line, and a reading with blocked lines can't be applied.

- spoken-readings: Apply readings to each line from left to right in one pass, using the longest match at each position. Inserted readings are verbatim and are never substituted again.

- spoken-readings: Never apply a reading to other spellings or capitalizations automatically, because `US` and `us` are different words.

- spoken-readings: A use identifies its zero-based input line and half-open UTF-8 byte range. An excerpt can select a use by its range in the supplied line.

- spoken-readings: When multiple case spellings first occur on the same line, list them in their order of appearance on that line.

- spoken-readings: If duplicate readings are supplied for the same exact term, use the first entry.

- spoken-readings: Excerpts try up to five neighboring words on each side, starting on the left. Count words in the source excerpt and keep substitutions intact at its edges.
