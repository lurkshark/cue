---
module: mix
---

## Motivation

Cuts, joins, fades and treatments are how an agent repairs a performance. Each has to be exact to the frame and cheap to create, because a script may try several and listen to a second of each.

## Interface

Operations on a value return a new value and leave the old one unchanged: `Clip`, `Silence`, `Gain`, `Fade`, `Concat` with gaps and crossfades, `Repeat`, `Insert`, `Remove`, `Replace`, `Lowpass`, `Highpass`, `Width`, `Pan` with an optional end position, `Reflections` and `Envelope`. Positions are frames. A value lists its joins.

## Added

### new:values-never-change
Every operation MUST return a new value and decode nothing. Using one value in two alternatives leaves both independent.

### new:exact-joins
Joins without a crossfade MUST keep every frame of both sides. A crossfade uses the overlap once, with equal power unless asked otherwise, and shortens the result by the overlap.

### new:insert-length
An insertion MUST add the length of the material minus twice its crossfade, and leave every frame outside the two joins as it was. `Remove` and `Replace` close exactly the given range.

### new:invalid-shapes
A range outside the value, an overlap or fade longer than its material, or a number that isn't finite MUST fail with the argument and the allowed range, before anything is decoded.

### new:source-map
A result MUST map each of its frames to the source frames it came from, including repeated material, both sides of a crossfade, and silence that has no source.

### new:treatments
Filters and stereo width MUST affect only the returned value, on both channels. Cutoffs run from 20 Hz to 20 kHz. Width runs from 0 to 2 and keeps the middle. Pan runs from -1 to 1, lowers the opposite channel and can move in a straight line to an end position.

### new:reflections
Up to twelve reflections MUST sound at their exact delays of 1 to 500 ms, each with its own level, pan and low-pass, without delaying the direct sound. The result includes the last tail.

### new:envelopes
An envelope MUST change the level only inside its interval, with straight ramps in amplitude at each end. Muting reaches exact zero. Overlapping intervals and ramps longer than the interval fail.

### new:loud-cuts
A value MUST report each hard cut that falls in sound that isn't quiet, with its position and a quieter boundary nearby if there is one. It measures only the audio around the cut.

### new:late-ranges
Reading a late range of a treated value MUST equal the same range of the whole, and decode only the range and the earlier audio that can still be heard in it. For each treatment that is never more than two seconds.

## Modified

## Removed

## Decisions

- Fades are linear in amplitude, and gain on previewed audio saturates at the PCM16 limits.

- Material inserted at either end of a recording has one crossfade, because it has only one neighbor.

- A one-frame overlap uses the midpoint of the equal-power curve. For an abrupt cut, suggest a quieter point within 10 ms across both channels if there is one, but leave the cut where it was requested.

- A join has either a gap or a crossfade. A crossfade can't reuse frames that the preceding join already overlapped.

- Omitted filters bypass processing. A band with two cutoffs must have the lower one as its high-pass. Pan uses linear stereo balance with unity gain on the favored channel.

- Cutoffs use first-order filters on the 48 kHz working clock. Reflections are delayed copies of the filtered source extent, so the output ends after the source's final frame plus the longest configured delay.

- Room treatment rounds and saturates the summed result once for PCM16 and reports clipping. A one-frame signal uses the starting pan.

- Scene volume fades are linear and reach both endpoints within their fade frames. The fade-in and fade-out together must fit inside the interval.

## Notes

Copy the calculations from `audio_splice.go`, `audio_joins.go`, `treatment.go` and `envelopes` handling in `packages/cue/internal/media`. Filters have memory. To read a late range, start early enough that the filter's state is bit-equal, or start every read at the same fixed block boundaries. Starting where the state differs by less than one step of PCM16 isn't enough. In a trial that changed 394 samples with a cutoff of 20 Hz. The states were bit-equal after 0.28 seconds.
