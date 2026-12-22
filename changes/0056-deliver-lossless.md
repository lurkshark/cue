---
module: cue
---

## Motivation

A rendered preview should be easy to share deliberately while retaining proof of what was delivered.

## Interface

cue render program [--gain-db DB --peak-limit DBFS], cue export REF PATH, cue publish REF, cue show delivery:ID, project.program.master(profile).

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:deliver-lossless-mastering
Cue MUST apply explicit master gain and peak ceiling to the whole assembled stereo signal. Report pre/post peaks, gain, format, frame count and digest. Default leaves compliant PCM unchanged. Block overload, nonfinite samples or a ceiling violation with an actionable gain adjustment. No silent clipping or hidden normalization.

### new:deliver-lossless-delivery
Export MUST copy verified bytes to a new path without registering approval. Publish MUST register a committed current render with stable ID, media digest, settings and manifest. Refuse temporary, stale or corrupted results. Repeated publication of the same revision and settings MUST avoid duplicate facts.

## Modified

## Removed

## Decisions
