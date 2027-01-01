---
module: mix
phase: applied
run: 20270101T004655-983af40de8b73d959bdfc1f8
---

## Motivation

Cuts, joins, fades and treatments are how an agent repairs a performance. Each has to be exact to the frame and cheap to create, because a script may try several and listen to a second of each.

## Interface

Operations on a value return a new value and leave the old one unchanged: `Clip`, `Silence`, `Gain`, `Fade`, `Concat` with gaps and crossfades, `Repeat`, `Insert`, `Remove`, `Replace`, `Lowpass`, `Highpass`, `Width`, `Pan` with an optional end position, `Reflections` and `Envelope`. Positions are frames. A value lists its joins.

## Added

### MIX-010
Every operation MUST return a new value and decode nothing. Using one value in two alternatives leaves both independent.

### MIX-011
Joins without a crossfade MUST keep every frame of both sides. A crossfade uses the overlap once, with equal power unless asked otherwise, and shortens the result by the overlap.

### MIX-012
An insertion MUST add the length of the material minus twice its crossfade, and leave every frame outside the two joins as it was. `Remove` and `Replace` close exactly the given range.

### MIX-013
A range outside the value, an overlap or fade longer than its material, or a number that isn't finite MUST fail with the argument and the allowed range, before anything is decoded.

### MIX-014
A result MUST map each of its frames to the source frames it came from, including repeated material, both sides of a crossfade, and silence that has no source.

### MIX-015
Filters and stereo width MUST affect only the returned value, on both channels. Cutoffs run from 20 Hz to 20 kHz. Width runs from 0 to 2 and keeps the middle. Pan runs from -1 to 1, lowers the opposite channel and can move in a straight line to an end position.

### MIX-016
Up to twelve reflections MUST sound at their exact delays of 1 to 500 ms, each with its own level, pan and low-pass, without delaying the direct sound. The result includes the last tail.

### MIX-017
An envelope MUST change the level only inside its interval, with straight ramps in amplitude at each end. Muting reaches exact zero. Overlapping intervals and ramps longer than the interval fail.

### MIX-018
A value MUST report each hard cut that falls in sound that isn't quiet, with its position and a quieter boundary nearby if there is one. It measures only the audio around the cut.

### MIX-019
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

- A nonempty gap records a hard join at each boundary with adjacent material. Joins and warnings use the returned value's frame coordinates. A warning has no suggested frame when all nearby boundaries are equally loud or louder.

- Crossfades also support an explicit linear curve. Both sides of a crossfade are retained as origins across the entire overlap, including its endpoints. Explicit silence returns an empty origin list.

- Gain and reflection levels use decibels, and envelopes use a nonnegative linear target with zero for mute. A reflection uses the source's equal-weight stereo average before its own filter, level and pan.

- Removing the entire range produces a zero-frame value. A repeat count gives the number of copies, with any specified overlap applied between copies.

## Notes

Copy the calculations from `audio_splice.go`, `audio_joins.go`, `treatment.go` and `envelopes` handling in `packages/cue/internal/media`. Filters have memory. To read a late range, start early enough that the filter's state is bit-equal, or start every read at the same fixed block boundaries. Starting where the state differs by less than one step of PCM16 isn't enough. In a trial that changed 394 samples with a cutoff of 20 Hz. The states were bit-equal after 0.28 seconds.

The retained facade delegates to `packages/mix/internal/playback`. Shape stubs and declarations are in the disposable `shape.go`. Implementation can extend the existing value and WAV paths in `value.go` and `write.go`. The `ReadWithClipping` callback exposes the value-clock position, channel and unclamped sample for the preview, including future mix overloads.

Targeted fail-first verification ran `CGO_ENABLED=0 go test ./packages/mix/evals -count=1 -run '^Test_MIX_01[0-9]_'` with provider keys unset. The evals compiled and each of MIX-010 through MIX-019 reported behavioral failures on the pre-implementation checkout.

`fireweed verify shape-audio` passed with CGO disabled and provider keys unset after moving clipping reports to `ReadWithClipping`. Fireweed reported advisory case-count warnings for MIX-010 and MIX-013.
The implementation streams immutable values through a shared read path. It verifies contributing sources and reserves native decode frames before publishing samples. Filters warm up on fixed half-second boundaries, and reflections share overlapping dry input ranges.

`CGO_ENABLED=0 go test ./packages/mix/... -count=1` passed with provider keys unset. A synthetic 44.1 kHz source also matched a whole read across split ranges after filtering, looping, crossfading and reflections. A two-frame clip at the end of a maximum-length repeat remained readable.

## Provenance

- evals 2027-01-01T00:54:55.580306886Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=122 failing=72 passing=50
- audit 2027-01-01T00:55:22.738602758Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T01:04:07.527460819Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=145 failing=0 passing=145

## Audit

No findings; checked MIX-010, MIX-011, MIX-012, MIX-013, MIX-014, MIX-015, MIX-016, MIX-017, MIX-018, MIX-019
