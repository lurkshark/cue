---
module: cue
---

## Motivation

Comparing three readings should take one invocation and no manual concatenation.

## Interface

cue listen --batch FILE|- [--page N|--out NEW.wav] [--stereo]; cue compare VOICE [SCENE:CUE[:START_MS:END_MS] ...]. Batch JSON is an ordered array of label, file or ref, start_ms, end_ms.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:batch-reels-batch
Build an ordered reel with 180 ms separating clips, return an index mapping each excerpt to source and reel offsets and preserve labels. File and stdin plans MUST agree. Reject missing sources, empty plans, invalid windows or duplicate source selectors without publishing partial output.

### new:batch-reels-paging
Large inline comparisons MUST page within transport limits with actual offsets and exact next_args. Split long clips without loss, preserve order and never duplicate the source tail. A complete export uses stereo and reports its path. Reject conflicting export and page options.

### new:batch-reels-speakers
Voice comparison MUST include listening references followed by selected performance excerpts for that voice, using explicit ranges first, then confirmed spans. Without listening references, include the current authorized generation sample locally when available. Never infer upload permission from a comparison. Return unresolved lines separately. Offer level matching with per-clip gain and headroom. Leave original audio unchanged.

## Modified

## Removed

## Decisions
