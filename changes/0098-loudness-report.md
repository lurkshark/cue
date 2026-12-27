---
module: cue
set:
    depends_on:
        - audio
---

## Motivation

A director must be able to see that a chapter is too quiet or that a master will distort. The design promises explicit loudness settings for delivery, and Cue has no loudness measurement at all. Scenes at -30.8 and -20.2 LUFS assemble without any sign of the difference.

## Interface

`cue check program` and `cue render program` add a `loudness` object to the program manifest and to each of its chapters:

- `integrated_lufs`, `max_momentary_lufs` and `max_short_term_lufs`
- `range_lu`
- `true_peak_dbtp`

A value the audio is too short or too quiet to support is null. Existing peak fields stay.

## Added

### new:program-loudness
Program checks and renders MUST report `loudness` for the finished stereo master, after gain, and for each chapter's part of that master. Check and render report the same values for the same inputs and settings.

### new:loudness-from-cache
A render that reuses saved audio MUST report the same `loudness` as one that bypasses the cache.

### new:earlier-manifests
Saved renders and deliveries without `loudness` MUST still open, verify, export and publish. Cue shows their manifests as they were saved.

### new:loudness-is-advice
Loudness values MUST NOT block a check, render or publication, and MUST NOT change the audio.

## Modified

## Removed

## Decisions

## Notes

Needs the change that adds loudness measurement to the `audio` module.

Round the reported values to 0.1 so that manifests stay the same across processors.

Measure while the master is being written instead of reading it again. Keep each chapter's values with its cached audio only if they are measured after gain, because a gain change moves them.
