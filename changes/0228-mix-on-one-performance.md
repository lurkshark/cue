---
bases:
    CUE-500: b6b34964
    CUE-508: eeb2b572
module: cue
---

## Motivation

An editor needs to place loops and make room for a sound under a complete performance while keeping the replacement and envelope controls used for repairs.

## Interface

Use one performance timeline for `scene.edit`, `scene.mix`, `scene.place`, listening and program inputs. A performance with no extra audio uses the same timing rules. A fixed sound can be placed on either kind of base. A track requires an independent recording job. Keep a change of recording settings from disabling unrelated mix features. Preserve the source mapping of repeated material, both sides of a fade and inserted silence.

## Added

### new:common-placement
Any scene MUST accept fixed sounds and independent tracks with trim, gain, pan, fades, peak normalization, reflections and loops, and allow `replace_ms` to suppress exactly the covered base interval without muting other placements. Reject an out-of-range replacement. Allow starts from zero through the gapped performance end inclusive and let tails extend beyond it.

### new:common-clock
Scene preview, applied playback, checks, render and the corresponding input to program assembly MUST agree on anchor positions and audio with gaps, envelopes and replacements together. Confirmed anchors follow edits once. Fixed positions keep their time and flag changed underlying audio. Preserve unaffected listening coverage and recheck new joins.

### new:refresh-performance
After a take, edit, placement or recording configuration changes, every reader MUST reflect current inputs including provider arrivals and removal of the last placement. Saved candidates and earlier renders retain their captured inputs. An unavailable linked recording leaves an identifiable unresolved placement. Keep independent fixed audio and valid gaps.

### new:resolved-recipe
Every scene MUST resolve its edited performance, confirmed anchors and gaps once, then apply envelopes and replacement intervals on that clock before adding treated placements. A short listen must equal that range of a full render without decoding unrelated material. Preserve the repair mapping to each source range, including repeated material, fade overlaps and inserted silence.

## Modified

### CUE-500
A gap MUST open at a quiet point of the edited performance even when it includes effects or ambience. Reject a cut through confirmed speech or audible base sound and suggest a nearby quiet point when available. Shift later performance and linked anchors by the gap length once. Keep automatic holds and fixed gap limits.

### CUE-508
In every scene `scene.edit` MUST edit the performance, including any embedded sounds. `scene.track(cue).edit` reads, sets and removes only the independent recording's edit. For an embedded cue explain which performance contains it and refuse an independent track.

## Removed

## Removed decisions

- refresh-scene-mixes: Whole project sounds and envelopes carry across an integrated or layered strategy change. Layered-only gaps and placements stay in the scene and are reported as unresolved under the integrated strategy.

- refresh-scene-mixes: @spec(CUE-489,CUE-490,CUE-501) Whatever reads a scene's audio compares the stored mix with the takes, edits, placements and strategy it was made from, and rebuilds it when they differ. Being stored is never taken as proof that a mix is current.

- layered-scenes: A layer must start between the beginning of the chapter and the end of its dry dialogue, inclusive. It may play past that end.

## Decisions

## Notes

Before replacing either dispatch, capture synthetic samples, positions, source mappings, coverage and errors from both paths. Include zero placements, moving a line anchor, a reflection tail, overload and removing the last placement before a take change. Consolidate both paths into one recipe using the mix module. Preserve CUE-496 for unresolved timing. Exercise a fixed loop in a fixed gap and replacement over an envelope. Compare short reads against a full render across restarts. Retain the bounded work and stale mix regressions from 0207–0212.
