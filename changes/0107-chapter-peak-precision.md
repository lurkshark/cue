---
module: cue
---

## Motivation

A single chapter can appear to exceed the requested true peak ceiling even when the same audio passes in the master report. This makes the delivery report misleading.

## Interface

Apply the master report's precision rule to chapter true peaks in program checks and renders. Preserve ordinary rounding and absent measurements.

## Added

### new:chapter-peak-precision
When rounding to tenths would place a compliant chapter true peak above the requested ceiling, program checks and render manifests MUST report enough precision to show the measured peak is within the ceiling. A chapter spanning the entire master MUST report the same true peak as the master.

## Modified

## Removed

## Decisions

## Notes

Exercise a fractional ceiling with a one-second 48 kHz stereo 1 kHz tone at 0.06 amplitude, multiplying the first 100 ms by four after PCM16 quantization. Try −11 LUFS and −1.04 dBTP. Verify both reports, the underlying measurement and ordinary rounding. Share the precision rule. Do not clamp actual measurements to the ceiling.
