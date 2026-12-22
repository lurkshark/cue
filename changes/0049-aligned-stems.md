---
module: cue
---

## Motivation

A producer must be able to audition an unscored edition and adjust an effect without changing speech.

## Interface

cue render SCENE DRAFT --stems; scene.mix.set_layers(edit); scene.mix.render(). Support a dry dialogue-only session and all four layer groups.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### new:aligned-stems-stems
Export aligned lossless dialogue, effects, ambience, music, unscored and master artifacts with the same frame count and a manifest of input hashes, ranges, gains and peaks. Quantized stems MUST sum exactly to unscored and then with music to master on unclipped material. Reject overflow without partially visible output.

### new:aligned-stems-selection
Committing a layered draft MUST make it the active mix for master and assembly. Changing only an effect gain leaves unrelated stems and all selected recordings byte-identical. Review impact MUST identify the changed mix and preserve unrelated approvals. Cold replays MUST match. Require repair authorization for affected issues on layer commits even when dialogue is unchanged.

## Modified

## Removed

## Decisions
