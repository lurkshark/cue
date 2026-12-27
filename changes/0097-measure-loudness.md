---
module: audio
---

## Motivation

A director must know how loud a program will sound before delivering it. Cue reports only the highest sample value, which says little about loudness. Two scenes measured at -30.8 and -20.2 LUFS assemble with no sign that one is far quieter. The highest sample can also be misleading. A test tone within a -1 dBFS peak limit reaches about +2 dB between samples, which can distort when a player converts it.

## Interface

The `audio` package measures stereo audio at 48 kHz that the caller supplies in order, in blocks of any size. The result holds the integrated loudness, the highest momentary and short-term loudness, the loudness range and the true peak. A value the audio can't support is marked as absent, separately from any number.

## Added

### new:integrated-loudness
Integrated loudness MUST follow ITU-R BS.1770 with its absolute and relative gates. The synthesized stereo test signals in EBU Tech 3341 MUST measure within 0.1 LU of their stated values.

### new:short-loudness
The highest momentary loudness MUST use 400 ms windows and the highest short-term loudness 3-second windows, as EBU Tech 3341 defines them, within 0.1 LU.

### new:loudness-range
Loudness range MUST follow EBU Tech 3342. Its synthesized test signals MUST measure within 1 LU of their stated values.

### new:true-peak
True peak MUST estimate the level between samples with at least four times oversampling. A tone whose highest point falls between samples MUST measure no more than 0.2 dB above or 0.4 dB below its real peak.

### new:absent-loudness
Audio that is silent, below the absolute gate or shorter than a window MUST report the affected loudness values as absent. The true peak of silence is also absent.

### new:loudness-blocks
Results MUST NOT depend on how the audio is divided into blocks.

## Modified

## Removed

## Decisions

## Notes

ffmpeg's `ebur128` filter gives an independent measurement while developing. Evals generate their signals and must not need ffmpeg.

Keep block energies instead of samples, so a long program needs little memory.
