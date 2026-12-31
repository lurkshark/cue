---
module: requests
---

## Motivation

What a model is asked to say is worked out from the script, the acting directions and the glossary. That code never touches the project catalog. A module for it can be tested with plain values, and the whole request compiler can follow.

## Interface

Given a line of dialogue, its direction and the glossary readings, the package returns the spoken text and the directed text. It can also find every use of a term in a list of lines, and list the other spellings of a term that differ only in case.

## Added

### new:whole-terms
A term MUST match only as a whole word or phrase, with Unicode letters, next to punctuation and at the start or end of a line. Part of a longer word never matches, and neither does a plural or another form.

### new:longest-reading
A reading MUST replace every exact, case-sensitive match in the spoken text. Where two terms overlap, the longest wins. Script spelling and punctuation outside a match stay as they are.

### new:directions-kept
Acting directions inside a line MUST stay next to the words they belong to. A direction that falls inside a phrase with a reading fails with an error that names the phrase.

### new:other-spellings
Listing other spellings MUST return each spelling of the whole term that differs only in upper and lower case, once, in the order of the lines, with the lines that contain it.

### new:phrase-around
Taking a short phrase around one use of a term MUST return neighboring whole words that contain the use, no longer than the given number of words. If the term occurs more than once and no use is named, it fails and lists the uses.

## Modified

## Removed

## Decisions

- Acting tags next to a matched phrase are preserved. A tag inside the phrase blocks the substitution on that line, and a reading with blocked lines can't be applied.

- Apply readings to each line from left to right in one pass, using the longest match at each position. Inserted readings are verbatim and are never substituted again.

- Never apply a reading to other spellings or capitalizations automatically, because `US` and `us` are different words.

## Notes

Copy `glossary_match.go`, `contextualExcerpt` in `line_test_quote.go` and `transcriptWords` in `transcript_match.go` from `packages/cue/internal/project`. Later changes in `cue` delete the originals. `representative_excerpt.go` stays, because comparing voices uses it.
