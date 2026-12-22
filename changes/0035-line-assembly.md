---
module: cue
---

## Motivation

Short pieces may arrive as separate line readings instead of one full performance.

## Interface

cue render --lines PLAN --out FILE and cue check --lines PLAN outside a project. Accept ordered JSON lines with speaker, text, take, trim_head_ms, trim_tail_ms, gap_ms, crossfade_ms and gain_db.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:line-assembly-line-edit
Resolve takes relative to the supplied plan. Decode mixed mono and stereo WAV and MP3 at differing sample rates. Check MUST return per-line source identity, effective spans and total duration after trims, spacing and fades, plus peak, without writing output. Reject missing files, an entire trimmed line or conflicting gap and crossfade on one boundary.

### new:line-assembly-line-export
Render MUST use the checked order and gains and produce a new 24 kHz mono PCM listening copy. Refuse clipped results and crossfades beyond either available side. Preserve the destination and all inputs on failure.

## Modified

## Removed

## Decisions
