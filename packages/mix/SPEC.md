---
depends_on:
    - audio
id_prefix: MIX
name: mix
---

# mix

Audio as a description that is decoded only where it is read: sources, cuts, treatments, mixes, mastering and measurements. It knows nothing about projects, scripts or commands.

## Specs

### MIX-001
Opening a source MUST report its rate, channels, frames, duration rounded up to a millisecond, byte digest, and peaks for each channel and for the mono mix when asked. Extra WAV chunks and odd padding are accepted. Nearly canceled stereo is told apart from silence.

### MIX-002
Opening a missing, unsupported or truncated source, or one that ends in a partial frame, MUST fail with a recognizably different error for each, and never with partial facts. Opening reads the structure of the file and decodes no audio unless peaks are asked for. Audio that can't be decoded MUST fail when it is read, and a full check finds it anywhere in the source.

### MIX-003
When an MP3 states its encoder delay and padding, both MUST be left out, so that frame zero is the first frame given to the encoder. When it doesn't, or the values don't fit, the whole file is decoded and the trim is reported as unknown.

### MIX-004
A value MUST present every source as 48 kHz stereo. Mono goes to both channels at the same level, and 48 kHz stereo PCM16 keeps its exact samples. A sample that conversion pushes out of range takes the nearest value in range.

### MIX-005
Reading a range MUST give exactly the samples that the same range has when the whole value is read, for any source rate, format, split into ranges and order of reading.

### MIX-006
Reading a range MUST decode no more than that range plus a fixed margin of one second. Creating a value, clipping it or asking for its length decodes nothing.

### MIX-007
If the source's bytes no longer have the digest that the value was made from, reading MUST fail with an error that names the source and never returns other audio.

### MIX-008
Before decoding, the package MUST tell the caller how many frames it needs. If the caller refuses, the read fails with the caller's error. Memory held for reading stays below 64 MiB however long the source is.

### MIX-009
Writing a value MUST produce a stereo PCM16 WAV at 48 kHz with the same samples for the same recipe on every run. A mono 16 kHz form for listening uses the stronger channel, and says so, where the mix would cancel.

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

### MIX-020
A placed sound MUST start at its exact frame, including before other sounds end, and sounds that overlap add up. The result is long enough for the last tail.

### MIX-021
Changing one placed sound MUST change only the frames where the old or the new sound is audible.

### MIX-022
A sound MAY suppress the base for an interval. Exactly that interval of the base MUST be silent, with everything else in the base unchanged.

### MIX-023
A looping sound MUST repeat with equal-power overlaps and end exactly at the requested frame. A loop needs at least three overlap lengths of material, or it fails.

### MIX-024
Ducking MUST lower only its own sound, by the given level, during the given intervals. Breaks shorter than 500 ms are joined. The level starts to fall up to 120 ms before speech and returns over 400 ms.

### MIX-025
Stems MUST all have the same length, and their sum MUST equal the whole mix exactly, sample by sample, when nothing is clipped.

### MIX-026
Reading a mix MUST report where its samples exceed full scale and by how much, and never clip or lower the level silently.

### MIX-027
Memory use MUST depend on the sounds that are heard at the same time, not on the length of the mix or the distance between sounds. A one-hour mix with 200 placed sounds works within 128 MiB.

### MIX-028
A mastered value MUST measure within 0.5 LU of the target and at or below the true peak ceiling. One gain applies to the whole value, so its balance stays the same except where a peak is reduced.

### MIX-029
If the target needs more than 6 dB of peak reduction, or the audio is too short or quiet to measure, mastering MUST fail with the loudest target that would work, or say that it can't be measured.

### MIX-030
The same input and settings MUST give identical samples in every process, whether the value is read whole or in ranges.

### MIX-031
Measurements of a range MUST describe that part of the finished audio. A range that covers everything has the same values as the whole. A rounded true peak never appears to exceed a ceiling that the audio meets.

### MIX-032
Measuring or mastering an hour of stereo MUST use less than 128 MiB, report progress at least once for each minute of audio, and stop within a second of being canceled.

### MIX-033
Levels and quiet spans MUST describe exactly the requested range, with positions counted from the start of the whole value. A silent range gives finite numbers or no value.

### MIX-034
Sustained tones MUST be listed in time order with their frequency within 3 percent, range and strength, and attacks with their time and rise. One ringing strike is one attack. Silence has neither.

### MIX-035
Searching for a sample MUST find its repetitions at other levels, rank them by score, join peaks that belong to one hit and mark weak matches as uncertain. A silent sample fails.

### MIX-036
Splitting a value into windows MUST cover every frame, including the last, with the given length and overlap.

### MIX-037
Analyzing a range MUST decode only that range and its margin.

### MIX-038
Every operation that reads audio MUST stop within a second of being canceled and return the cancellation. This includes generated silence, repeated material and work after decoding.

### MIX-039
A read that can't stay below 64 MiB, for instance because a value was mixed with itself many times, MUST fail before it produces a sample, with an error the caller can recognize. Finding this out never takes more than a second.

## Decisions

- read-audio: An MP3 can't be entered at any point without earlier frames. The package keeps an index of frame positions so that a late range doesn't decode the start of the file. The caller can store the index and pass it back.

- read-audio: A mono MP3 counts as one source channel, even when the decoder expands it to two.

- read-audio: Peaks are linear amplitudes relative to full scale, with PCM16 samples scaled by 32768. The stereo downmix peak is taken after averaging each frame's signed samples with equal weights.

- read-audio: A WAV with fewer PCM bytes than it declares is truncated. A complete data chunk that ends mid-frame is a separate failure, a partial final frame.

- read-audio: Recognize WAV and MP3 by content, never by file extension. Refuse an MP3 stream that changes sample rate or channel count.

- read-audio: Mono playback averages the two channels. If the average is within half a PCM16 sample of silence while the stereo signal is active, play the channel with the stronger peak in that range instead.

- read-audio: Clip bounds are relative to the audio being clipped. A source length that falls between working frames rounds up.

- read-audio: Decode budgets count native source frames, including any decoded margin. A refused decode or a changed source leaves the caller's range buffer untouched.

- read-audio: An origin uses the native presentation clock after valid MP3 trim. At a fractional position it gives the source frame at or immediately before the corresponding working-frame timestamp. MP3 trim facts report the declared encoder delay and padding.

- read-audio: A saved MP3 index is reusable for the same source bytes. A stale or invalid index may be ignored and rebuilt.

- read-audio: When cancellation requires choosing one stereo channel and both have the same peak, listening uses the left channel.

- shape-audio: Fades are linear in amplitude, and gain on previewed audio saturates at the PCM16 limits.

- shape-audio: Material inserted at either end of a recording has one crossfade, because it has only one neighbor.

- shape-audio: A one-frame overlap uses the midpoint of the equal-power curve. For an abrupt cut, suggest a quieter point within 10 ms across both channels if there is one, but leave the cut where it was requested.

- shape-audio: A join has either a gap or a crossfade. A crossfade can't reuse frames that the preceding join already overlapped.

- shape-audio: Omitted filters bypass processing. A band with two cutoffs must have the lower one as its high-pass. Pan uses linear stereo balance with unity gain on the favored channel.

- shape-audio: Cutoffs use first-order filters on the 48 kHz working clock. Reflections are delayed copies of the filtered source extent, so the output ends after the source's final frame plus the longest configured delay.

- shape-audio: Room treatment rounds and saturates the summed result once for PCM16 and reports clipping. A one-frame signal uses the starting pan.

- shape-audio: Scene volume fades are linear and reach both endpoints within their fade frames. The fade-in and fade-out together must fit inside the interval.

- shape-audio: A nonempty gap records a hard join at each boundary with adjacent material. Joins and warnings use the returned value's frame coordinates. A warning has no suggested frame when all nearby boundaries are equally loud or louder.

- shape-audio: Crossfades also support an explicit linear curve. Both sides of a crossfade are retained as origins across the entire overlap, including its endpoints. Explicit silence returns an empty origin list.

- shape-audio: Gain and reflection levels use decibels, and envelopes use a nonnegative linear target with zero for mute. A reflection uses the source's equal-weight stereo average before its own filter, level and pan.

- shape-audio: Removing the entire range produces a zero-frame value. A repeat count gives the number of copies, with any specified overlap applied between copies.

- combine-audio: Speech intervals for ducking are found in windows of 20 ms.

- combine-audio: Count overloads as individual channel samples above full scale, measured before PCM16 encoding. Preview audio encodes those samples at the PCM16 limits.

- combine-audio: Normalize a layer's peak on its trimmed direct signal, before fades, gain, pan and room treatment. The target is above zero and at most full scale, and the signal can't be silent.

- combine-audio: Ducking anticipates speech by the full 120 ms when the chapter has that much audio before it. Without a ducking amount, the layer keeps its level.

- combine-audio: Normalize a loop from its trimmed source and treat the whole looped span as one signal. Reflections keep their ordinary decay after the loop ends.

- combine-audio: Speech is active at −50 dBFS RMS or above in either dry dialogue channel, after boundary fades. Ducking ramps linearly in amplitude, uses the stronger attenuation where ramps meet and can only lower the layer.

- combine-audio: Every stem covers the whole chapter clock. An empty group produces a silent stem.

- combine-audio: Every sum of stems, including the unscored mix and the master, must fit the signed PCM16 range. Otherwise refuse the mix.

- combine-audio: Stems and committed layered mixes use the same grouped PCM16 encoding, so the stems add up exactly to the master.

- combine-audio: Placement trims count inward from the ends of the dry sound, before any treatment.

- combine-audio: A mix preview reports amplitudes above absolute full scale through `ReadMix`. A read with a clipping callback reports signed PCM16 saturation, including positive 32768. Reads and writes without a report refuse saturation.

- combine-audio: Stem group names must be nonempty and unique. The base and unscored selections reference named groups, and each group can appear at most once in the unscored selection.

- master-and-analyze: Targets run from -40 to -5 LUFS and ceilings from -9 to 0 dBTP.

- master-and-analyze: The master loudness report retains extra true peak precision when rounding to tenths would display a compliant measurement above a fractional ceiling.

- master-and-analyze: Measure RMS on the equal-weight mono mix of the original source frames, linear relative to full scale.

- master-and-analyze: Quiet and attack estimates use 10 ms RMS blocks from the louder channel, with quiet below −50 dBFS. An attack candidate rises by at least 12 dB over the preceding 30 ms, reaches at least −40 dBFS, and is grouped with candidates within 60 ms of its onset.

- master-and-analyze: Tone estimates use the louder channel in each approximately 40 ms Hann-windowed spectrum. A tone needs at least 75 percent of the spectral energy near the dominant peak and consistent pitch over approximately 80 ms.

- master-and-analyze: Event candidates use audible runs with gaps of up to 30 ms bridged. Ending candidates bridge up to 150 ms between active blocks, show up to 450 ms of the end of each sustained run, and retain the final run even if it is brief.

- master-and-analyze: Sound search ranks absolute normalized waveform correlations in the target sample clock, using the stronger sample channel and the best correlation across target channels. It offers scores of at least 0.35, marks scores below 0.80 and constant templates uncertain, and suppresses lower-scoring peaks within half the sample length or 1 ms, whichever is longer.

- master-and-analyze: An empty in-bounds measurement or analysis interval has zero linear levels, no loudness or true peak, and no activity spans.

- stop-audio-reads: @spec(MIX-038) Cancellation is part of the read options, so an operation added later can be stopped in the same way.
