---
module: cue
---

## Motivation

Separating a knock from speech requires precise, repeatable, non-destructive source cuts.

## Interface

Hosted take.audio, audio.clip(start,end), clip_frames(start,end), audio.silence(ms), audio.gain(db), audio.fade(in_ms,out_ms), listen(audio,label=...). cue listen HANDLE.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:immutable-clips-values
Audio values MUST retain digest, source rate, channels, exact frame counts, stage and time map. Resolve source selections once onto 48 kHz stereo with channel preservation, mono duplication and duration-correct resampling. Nested frame clips MUST equal direct selection. Reject contradictory units, empty and invalid spans.

### new:immutable-clips-process
Silence MUST have exact length. Gain and fades MUST affect only the returned value. Zero gain adjustment preserves samples. Disallow nonfinite parameters and overlapping fades longer than the material. Reusing an input in two alternatives MUST leave both independent.

### new:immutable-clips-audition
listen MUST return only requested labeled audio handles with range, stage, duration, identity and expiry. A new process MUST be able to hear the exact preview via the ordinary bridge. Reject wrong-project or expired handles and offer regeneration without granting a decision.

## Modified

## Removed

## Decisions
