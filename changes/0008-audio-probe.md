---
module: cue
---

## Motivation

A long take or final program should be inspectable before any project exists.

## Interface

cue probe FILE on mono and stereo PCM WAV and MP3. Include noncanonical RIFF chunks and long input.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:audio-probe-wav
probe MUST report input sample rate, decoded channels, frame count per channel, duration_ms rounded upward, byte digest, absolute peak and downmixed peak for PCM16 WAV. Honor ancillary chunks and odd padding. Distinguish nearly canceled stereo from actual silence.

### new:audio-probe-mpeg
For MP3 probe MUST measure decoded audio, including both channels, and support files longer than a single audition without returning samples. Probe uses caller paths independently of project state.

### new:audio-probe-invalid
Missing files, unsupported formats, truncated PCM, partial final frames and undecodable streams MUST give distinguishable actionable failures with no misleading successful metadata or modifications.

## Modified

## Removed

## Decisions
