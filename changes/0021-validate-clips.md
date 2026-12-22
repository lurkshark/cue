---
module: cue
fixes:
  - CUE-040
---

## Motivation

A ferry preview accepted a past-end take call after the first option and wrote a WAV. While rearranging a recipe, a director can leave a cut outside the option and trust a partial experiment. CUE-040 requires a late bad clip to reject the whole run.

## Interface

Use cue.Run. Check each executed take and room call, including an invalid stand-alone clip after an otherwise valid option, before publishing anything.

## Added

## Modified

## Removed

## Decisions
