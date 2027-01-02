---
bases:
    CUE-473: a5d5e17b
    CUE-506: "36822e39"
    CUE-676: 2b7cc6c6
    CUE-680: 2ea8d333
module: cue
---

## Motivation

A separately recorded rain bed needs its own placement and approval even when the door slam was performed with dialogue. Switching how a sound is produced can otherwise leave two copies in the mix.

## Interface

Apply the configured scene plan to `production.compile`, `production.plan`, `production.missing_recordings`, selection, repair and review. Show each cue's owner in scene inspection. Report the performance first and independently recorded sounds in script order. Treat an unlinked music cue as a separate import. Preserve all existing spending protections.

## Added

### new:scene-job-scope
Forecast, compilation, orders and take checks MUST agree on required jobs and request inputs. Include only generated jobs in compilation. A selected import stays kept with unknown match. A missing supplied take needs import. Imports need neither a paid request nor voice references. A blocked performance leaves the independent requests inspectable.

### new:job-approval
A take approval MUST follow its recorded job's script inputs. Edits to embedded cues affect the performance. Independent jobs depend on their own cue. A provider or reference change alone can affect request matching without making the recorded words outdated. Restoring inputs finds earlier verified takes. Repair and review identify the owner of a disputed cue.

### new:embedded-conflict
When a change embeds a still-placed cue or separates one still present in the selected performance, preview MUST identify the cue and competing recordings. Keep the audio and prevent double playback until the competing placement is removed or the selected performance is replaced. Never automatically add an embedded cue.

## Modified

### CUE-473
For a final pause owned by the performance, `cue check` MUST compare requested silence with audio after the last event on that recording. Add consecutive owned pauses, ignoring independent sounds and score. Omit `final_pause` for assembly pauses and damaged takes.

### CUE-506
`scene.suggest_mix` MUST propose gaps and placements only for independent recorded cues using existing marks, transcripts and quiet points. Report uncertain positions as unresolved. Never create marks, replace an existing mix or insert a pause already owned by the performance.

### CUE-676
Every active scene MUST report each independently recorded effect, ambience or music cue with a selected recording that the scene never plays. Its linked placement, audible use of audio from that recording or removal of the cue resolves the problem. Exclude embedded cues.

### CUE-680
For a missing job that its configured source can generate, `cue next` MUST continue a matching order or guide preparation, a producer grant and submission, one step at a time with estimate and reserve. Suggest a supplied recording for imports. Never prepare an order twice.

## Removed

## Removed decisions

- takes-and-sounds: An integrated scene needs one recording of the complete performance. A layered scene needs a dialogue performance and one recording for each effect, ambience and music cue.

- takes-and-sounds: A sound cue in a layered scene can't be named `performance`, because that ID belongs to the scene's dialogue recording.

- takes-and-sounds: A layered sound cue still needs a recording when its strategy has no generation route for that kind of sound.

- find-passages: A final pause doesn't count if an ambience cue follows it, because an integrated recording includes ambience. A music cue after the pause doesn't matter.

- policy-and-decisions: A take approval covers the original recording and the script inputs for its job. The approval of a layered sound follows its own cue, so dialogue changes don't affect it.

- find-unfinished-scenes: @spec(CUE-677) Whether a recording is outdated depends on the script inputs that a take's approval covers. A changed strategy, provider or reference alone never makes a recording outdated.

## Decisions

## Notes

Compare a mixed performance followed by placed rain against the same script with independent effects. Cover selected imports, generated orders, removed jobs, a changed line and a final pause followed by independent ambience. Preserve the existing ability to approve an outdated reading. Approval cannot fix duplicate audio.
