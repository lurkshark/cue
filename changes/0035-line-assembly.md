---
module: cue
---

## Motivation

Short pieces may arrive as separate line readings instead of one full performance.

## Interface

cue render --lines PLAN --out FILE and cue check --lines PLAN outside a project. Accept a JSON object containing a boolean draft flag and an ordered lines array. Each line has speaker, text, take, trim_head_ms, trim_tail_ms, gap_ms, crossfade_ms and gain_db.

Use cue check --lines --source FILE to obtain an editable draft plan on stdout. Feed the plan back to the ordinary line checker and renderer. Exercise blank paragraphs, CRLF, two missing files, a draft with all files present and the same finished plan. Set draft to false explicitly once the text is ready.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:line-assembly-line-edit
Resolve takes relative to the supplied plan. Decode mixed mono and stereo WAV and MP3 at differing sample rates. Check MUST return per-line source identity, effective spans and total duration after trims, spacing and fades, plus peak, without writing output. Reject missing files, an entire trimmed line or conflicting gap and crossfade on one boundary.

### new:line-assembly-line-export
Render MUST use the checked order and gains and produce a new 24 kHz mono PCM listening copy. Refuse clipped results and crossfades beyond either available side. Preserve the destination and all inputs on failure.

### new:line-assembly-prepare
Preparing prose MUST create one ordered narrator line per nonempty paragraph with distinct suggested take paths. Preserve punctuation and mark the plan as a draft. Checking an unfinished plan MUST list all missing or empty takes together and show draft status. Block rendering until the draft flag is cleared and every line is available. Keep one line-plan format.

## Modified

## Removed

## Decisions
