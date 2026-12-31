---
module: mix
set:
    depends_on:
        - audio
---

## Motivation

Today Cue decodes a whole file before a script can use a second of it, so a long production runs out of the script's budget. The design makes audio a description that is decoded only where it is played or measured. That needs a new foundation, so audio values move to a module of their own.

## Interface

The package opens a WAV or MP3 source supplied by the caller and returns its facts and an audio value. A value has a length in frames at 48 kHz stereo and can read any range of samples. It also has:

- a digest of the recipe that made it
- a map from its frames to source frames
- the errors a caller can recognize: unsupported format, damaged file, changed source, invalid range

The caller supplies a function that is told how many frames are about to be decoded and can refuse. The package opens no files by name and knows nothing about projects.
`Check` reads a whole source once and reports silence or audio that can't be decoded.

## Added

### new:file-facts
Opening a source MUST report its rate, channels, frames, duration rounded up to a millisecond, byte digest, and peaks for each channel and for the mono mix when asked. Extra WAV chunks and odd padding are accepted. Nearly canceled stereo is told apart from silence.

### new:damaged-files
Opening a missing, unsupported or truncated source, or one that ends in a partial frame, MUST fail with a recognizably different error for each, and never with partial facts. Opening reads the structure of the file and decodes no audio unless peaks are asked for. Audio that can't be decoded MUST fail when it is read, and a full check finds it anywhere in the source.

### new:mp3-trim
When an MP3 states its encoder delay and padding, both MUST be left out, so that frame zero is the first frame given to the encoder. When it doesn't, or the values don't fit, the whole file is decoded and the trim is reported as unknown.

### new:working-rate
A value MUST present every source as 48 kHz stereo. Mono goes to both channels at the same level, and 48 kHz stereo PCM16 keeps its exact samples. A sample that conversion pushes out of range takes the nearest value in range.

### new:range-equals-whole
Reading a range MUST give exactly the samples that the same range has when the whole value is read, for any source rate, format, split into ranges and order of reading.

### new:decode-what-is-read
Reading a range MUST decode no more than that range plus a fixed margin of one second. Creating a value, clipping it or asking for its length decodes nothing.

### new:changed-source
If the source's bytes no longer have the digest that the value was made from, reading MUST fail with an error that names the source and never returns other audio.

### new:caller-budget
Before decoding, the package MUST tell the caller how many frames it needs. If the caller refuses, the read fails with the caller's error. Memory held for reading stays below 64 MiB however long the source is.

### new:write-wav
Writing a value MUST produce a stereo PCM16 WAV at 48 kHz with the same samples for the same recipe on every run. A mono 16 kHz form for listening uses the stronger channel, and says so, where the mix would cancel.

## Modified

## Removed

## Decisions

- An MP3 can't be entered at any point without earlier frames. The package keeps an index of frame positions so that a late range doesn't decode the start of the file. The caller can store the index and pass it back.

- A mono MP3 counts as one source channel, even when the decoder expands it to two.

- Peaks are linear amplitudes relative to full scale, with PCM16 samples scaled by 32768. The stereo downmix peak is taken after averaging each frame's signed samples with equal weights.

- A WAV with fewer PCM bytes than it declares is truncated. A complete data chunk that ends mid-frame is a separate failure, a partial final frame.

- Recognize WAV and MP3 by content, never by file extension. Refuse an MP3 stream that changes sample rate or channel count.

- Mono playback averages the two channels. If the average is within half a PCM16 sample of silence while the stereo signal is active, play the channel with the stronger peak in that range instead.

- Clip bounds are relative to the audio being clipped. A source length that falls between working frames rounds up.

## Notes

Copy `probe.go`, `mp3.go`, `wav.go`, `reference.go` and the conversion in `audio_value.go` from `packages/cue/internal/media`. Those hold a decoded buffer. The new value holds a source and an operation list instead. PCM WAV ranges can be read directly.

Don't use the MP3 decoder's own `Seek`. It decodes only one earlier frame, which gave wrong samples in 56 of 200 random positions. Start a new decoder at least 10 frames early and discard that audio. A damaged start can panic, so keep the recovery in `mp3.go`.
