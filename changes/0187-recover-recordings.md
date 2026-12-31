---
module: cue
---

## Motivation

A recording that was paid for must never be lost because the project couldn't store it at that moment. Recovery needed its own command and the right moment to run it. Now `cue sync` and `cue submit` do it without being asked.

## Interface

`cue sync` first recovers recordings that arrived and weren't recorded, without contacting anyone. `cue submit ORDER` does the same for its own parts.

## Added

### new:was-cue-213
If a complete recording arrives and the catalog can't be written, its exact bytes and IDs MUST be kept with the part across restarts. `cue submit` fails and names the part. The next `cue sync` records it without a request or another hold.

### new:was-cue-214
A kept recording whose bytes or IDs differ from what arrived MUST be refused and reported, with the hold unchanged. It can't be played or selected before it is recovered.

### new:was-cue-196
If the work stopped between storing the audio and recording it, `cue sync` MUST check the request, the bytes and the IDs and then record the part. Repeating it changes nothing.

### new:was-cue-197
A complete recording without a generation ID MUST be recovered as playable, with its charge unsettled. An ID is never invented.

## Modified

## Removed

## Decisions

## Notes
