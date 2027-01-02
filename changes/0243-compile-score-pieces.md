---
module: requests
---

## Motivation

A 12-second entrance and a 30-second reprise can come from one full theme. The producer needs a single reproducible request and a per-track estimate.

## Interface

Expose pure compilation of a project piece with brief, requested track duration in whole milliseconds, score settings, an optional integer seed and rate availability. Accept `generated` with `google/lyria-4` via fal or OpenRouter in scene planning as well as piece compilation. The score setting alone permits `output_format` for generated music. Use the corresponding music builder. Until the transport exists an offline request confers no submission capability. Imported and disabled sources produce no generation request. Scene compilation never includes the piece.

## Added

### new:piece-direction
A generated piece MUST produce one prompt explicitly requesting instrumental music without vocals, containing the brief and the requested duration expressed in seconds without losing milliseconds. Include no dialogue, cast clips, placements or listening samples. Reject a blank brief or incompatible route with the offending field. Validate the final composed prompt with the chosen builder and identify length or control errors before submission.

### new:piece-seed
A supplied seed MUST reach the builder only as a generation control, never in the prompt. Reject it on a route without seed support, naming the field and route. Omitting it leaves the request without a seed.

### new:piece-length
A generation target outside 45,000 through 300,000 ms MUST be blocked with the requested duration and guidance to import, reuse or explicitly choose a different generation length. Never silently lengthen a purchase. This planning range does not constrain imported audio, placements or actual returned length.

### new:piece-request-identity
A piece request MUST identify its provider, model, supplier where applicable, audio format, any seed and exact submitted input. A changed brief, requested length, format, provider or seed changes the digest. IDs, revisions, rate, placements, unrelated scene changes and number of uses do not. Preserve identical-request reuse. Reject a format unsupported on the chosen route.

### new:track-estimate
A track estimate MUST use one unit at the applicable rate in USD micros rounded upward once, independent of duration. Use the historical fixture of 100,000 micros for either route absent a rate override. An explicitly unavailable rate stays unpriced. Reject overflow. Report the track basis even for a computable blocked estimate.

## Modified

## Removed

## Decisions

## Notes

Exercise both routes with a 60-second piece placed for 12 and 30 seconds, an edited brief, both boundary durations, a fractional price and invalid output controls. Compare no seed, seed zero and two different seeds on OpenRouter, and a seed refused on fal. A music setting must leave scene, audition and line-test request bytes unchanged. Keep configuration validation and the piece compiler in agreement.
