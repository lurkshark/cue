---
module: cue
---

## Motivation

Several scenes should play as one stereo drama with reproducible boundaries.

## Interface

cue program --check, cue program, project.program.render(), cue render program and cue show program. Default to ordered active scene mixes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:program-timeline-sequence
Assemble integrated and layered editions from verified active scene renders in playback order. Accept default gap_ms and per-scene gap_before_ms with zero initial default. Resolve order, leading silence, extensions and end-exclusive chapter frames. Program durations MUST be able to exceed a single-scene audition limit. Use only active scenes. Retiring a chapter leaves prior masters, takes and decisions inspectable. On restoration revalidate dependencies before reuse. An empty roster cannot render.

### new:program-timeline-manifest
Check MUST return deterministic complete-program digest, duration, chapter IDs, dry and rendered digests, input revisions, frame ranges and peaks without registering a delivery. Rendering MUST provide a lossless stereo master and individual chapters. Corresponding PCM ranges MUST match. Reject gaps referencing unknown scenes and oversize RIFF before publishing output.

## Modified

## Removed

## Decisions
