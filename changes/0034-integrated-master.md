---
module: cue
---

## Motivation

A recipe for correcting one integrated performance must remain usable from a short command.

## Interface

cue mix-check SCENE [DRAFT], cue audition SCENE DRAFT [JOIN], cue render SCENE [DRAFT], cue master SCENE. Draft JSON audio_sha256, ordered cuts with name, start_ms, end_ms, gap_before_ms, gain_db, crossfade_ms and optional tail_ms.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:integrated-master-draft
Check MUST validate the selected source digest and cut list, report decoded duration, named output spans, loud boundaries, peak and overloads without writing a master. Support repeated cuts, end_ms zero through EOF, independent pauses, trims and crossfades. Fail stale sources and invalid ranges.

### new:integrated-master-preview
Audition MUST produce a bounded stereo window around the selected join with source and output clocks. render with a supplied draft MUST produce a separate preview artifact and manifest without changing selection. The same frames MUST match the full preview.

### new:integrated-master-master
master MUST render the active edit, defaulting to uncut audio, with stable PCM, provenance, peak and frame count. Reject clipped output with recovery guidance before finalizing. Preserve earlier renders and allow explicit export to a fresh file. No automatic publication.

## Modified

## Removed

## Decisions
