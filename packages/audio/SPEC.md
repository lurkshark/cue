---
depends_on: []
id_prefix: AUD
name: audio
---

# audio

Sound processing that needs no project, catalog, file or command.

## Specs

### AUD-001
Converting F frames from rate A to rate B MUST produce F x B / A frames, rounded up. Output frame k represents the source at time k / B, so a sound keeps its position.

### AUD-002
Tones up to 90% of half the lower rate MUST keep their level within 0.5 dB.

### AUD-003
When converting to a higher rate, false tones from a tone up to 90% of half the source rate MUST be at least 80 dB below it. When converting to a lower rate, a tone at least 10% above half the output rate MUST come out at least 80 dB below its original level.

### AUD-004
Any requested output range MUST equal the same frames of the full conversion exactly, whatever ranges were requested before.

### AUD-005
The signal before the first source frame and after the last MUST be treated as holding that frame's value. A constant signal stays constant to both ends.

### AUD-006
When the two rates are equal, output samples MUST equal the source samples exactly.

### AUD-007
A rate or frame count that isn't positive, or a range outside the output, MUST return an error and no samples.

### AUD-008
Integrated loudness MUST follow ITU-R BS.1770 with its absolute and relative gates. The synthesized stereo test signals in EBU Tech 3341 MUST measure within 0.1 LU of their stated values.

### AUD-009
The highest momentary loudness MUST use 400 ms windows and the highest short-term loudness 3-second windows, as EBU Tech 3341 defines them, within 0.1 LU.

### AUD-010
Loudness range MUST follow EBU Tech 3342. Its synthesized test signals MUST measure within 1 LU of their stated values.

### AUD-011
True peak MUST estimate the level between samples with at least four times oversampling. A tone whose highest point falls between samples MUST measure no more than 0.2 dB above or 0.4 dB below its real peak.

### AUD-012
Audio that is silent, below the absolute gate or shorter than a window MUST report the affected loudness values as absent. The true peak of silence is also absent.

### AUD-013
Results MUST NOT depend on how the audio is divided into blocks.

### AUD-014
After the requested gain, the true peak of the output MUST be at or below the ceiling, as this package measures it.

### AUD-015
Output MUST have the same frame count as the input, with every sound at its original position.

### AUD-016
Both channels MUST receive the same reduction at every frame, so sounds keep their place between left and right.

### AUD-017
More than 500 ms away from any peak above the ceiling, output MUST be within 0.1 dB of the requested gain. If no peak is above the ceiling, the output is exactly the input times the gain.

### AUD-018
A steady 100 Hz tone raised 6 dB above the ceiling MUST come out with less than 1% total harmonic distortion.

### AUD-019
The reported reduction MUST match the largest one applied within 0.1 dB, and is zero when nothing was reduced.

### AUD-020
Output and the reported reduction MUST NOT depend on how the audio is divided into blocks.

### AUD-021
A gain or ceiling that isn't finite, a ceiling above 0 dB, or a sample that isn't finite MUST return an error.

### AUD-022
For valid inputs the streaming limiter MUST emit the same stereo frames in the same order and report the same maximum reduction as LimitTruePeak, independently of input block boundaries. It MUST process with bounded working storage and emit audio before more than two seconds of input accumulate, without requiring the caller to retain consumed input. A failure from the output consumer MUST stop processing and reach the caller.

### AUD-023
The trial meter MUST return the same integrated loudness, including absence, as LoudnessMeter for the same frames. It MUST report excess exactly when a ceiling and a measured true peak are both present and the peak is strictly above that ceiling. Results MUST be independent of block boundaries.

### AUD-024
For speech-like stereo audio whose level varies, `LoudnessMeter` MUST take no more than eight times as long as `LoudnessTrialMeter` takes for the same frames, with the trial's ceiling set to the audio's true peak.

### AUD-025
The reported true peak MUST be the highest of all samples and all interpolated points between them, wherever it falls. This includes a peak between two samples that are both lower than an earlier peak, a peak in only one channel, one that crosses a block boundary and one in the last gap. Reading `Result` part way through and then adding more audio gives the same final result as reading it once.

## Decisions

- band-limited-resampling: Output ranges use half-open frame indices. An empty range at any position through the output frame count returns zero samples.

- band-limited-resampling: The caller fills blocks identified by absolute source frame index, and each requested block is within the source frame count. A block read error ends the conversion and returns no samples.

- band-limited-resampling: A conversion whose rounded frame count exceeds int64 returns an error. A nonempty range with a nil reader returns an error.

- measure-loudness: The zero-value `audio.LoudnessMeter` accepts blocks of left-right sample pairs through `Add` and exposes the measurements through `Result`. Each result field uses `nil` for absence and a pointer to a number for a measured value.

- measure-loudness: Loudness range samples complete 3-second windows from the supplied program every 100 ms. The meter uses the nearest ranked observations for the 10th and 95th percentiles as in EBU Tech 3342.

- measure-loudness: True peak uses 8× interpolation with zero padding at the input boundaries and measures from the first through the last supplied frame. `Result` leaves the stream open for further blocks.

- true-peak-limiter: `audio.LimitTruePeak` accepts the ordered blocks of one program as variadic block arguments. It returns the complete output as one stereo frame slice, the maximum reduction in dB, and an error.

- bounded-limiting: `audio.NewTruePeakLimiter` takes the gain, ceiling, and a synchronous output callback. `Add` takes consecutive blocks, and `Finish` sends remaining frames through the same callback and returns the maximum reduction.

- bounded-limiting: Callback output blocks are valid for the duration of the callback. A callback error ends output for the stream and is returned by the `Add` or `Finish` call that encountered it.

- bounded-limiting: The constructor rejects a nil callback. Invalid samples and callback errors are terminal, and later calls return the same error.

- bounded-limiting: After a successful `Finish`, subsequent `Finish` calls return the recorded reduction and `Add` returns an error.

- loudness-trials: `audio.NewLoudnessTrialMeter` takes a `*float64` ceiling in dBTP and returns an error for nonfinite values. `Add` consumes consecutive stereo blocks and allows the caller to reuse the block storage when it returns.

- loudness-trials: `Result` reports `IntegratedLUFS` as nil when absent and returns `PeakExceedsCeiling` as a boolean. Repeated reads describe the supplied prefix and leave the meter open for more blocks.

- faster-peak-report: faster-peak-report: The time limit is relative to the trial meter, so it doesn't depend on the speed of the computer. The measured ratio was about 30 before the change and between 1 and 2 with a prototype.
