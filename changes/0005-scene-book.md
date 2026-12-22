---
module: cue
---

## Motivation

A production needs a durable performance script for each ordered scene.

## Interface

cue add-scene ID SOURCE_REF; cue import scene FILE --id ID [--base REV]; cue show scene:ID; cue context ID. Accept JSON title, source ref, beat, notes, draft, location, cues and turns. For example, after creating the voice lina and source story, import this scene as 01.

```json
{"title":"The call","source":"source:story","beat":"Lina recognizes the signal","draft":false,"location":"relay","notes":"No score","cues":[{"id":"signal","kind":"sfx","description":"Low then high","duration_ms":1100},{"id":"reply","kind":"dialogue","voice":"lina","text":"Are you still there?"}],"turns":[{"cue":"reply","delivery":"Quietly"}]}
```

Use cue retire scene:ID --base REV --reason TEXT and cue restore scene:ID --base REV --reason TEXT. Retire a middle chapter and an unfinished draft in separate trials. Reopen each project before restoring. Check active order, retained documents and stale-base rejection.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### new:scene-book-sequence
add-scene MUST append a unique draft citing an existing source. Import of the documented JSON shape MUST fill a draft or append a new scene, maintain playback order on replacement and require the current base for replacement of authored material. Show the exact ordered document and stable cue IDs on reopen.

### new:scene-book-dialogue
A ready scene MUST have a title, source, beat, at least one dialogue cue with voice and canonical text, and one turn with delivery per spoken cue. Reject unresolved voices, duplicated IDs, extra turns and missing deliveries with the offending subject. Drafts may be incomplete and MUST be marked as such.

### new:scene-book-sound-intent
Accept pause, sfx, ambience and music cues with description text and positive duration_ms, optional nonnegative start_ms, without assigning speech. context MUST combine the brief, cited text, beat, notes, pronunciation entries when present, only used voices, timed cues and strategy guidance. Leave other scenes untouched on edits.

### new:scene-book-membership
A director MUST be able to retire and restore a scene at the current revision with a recorded reason. Preserve its ID, script, history and place in the source order. Show retired scenes separately. Exclude them from active work and next. Reject stale bases, duplicate transitions and reuse of a retired ID. Restoring a draft brings back its blockers.

## Modified

## Removed

## Decisions
