---
fixes:
    - CUE-040
module: cue
phase: audit
run: 20261222T044515-761156e8941de1b1a58dccd7
---

## Motivation

A ferry preview accepted a past-end take call after the first option and wrote a WAV. While rearranging a recipe, a director can leave a cut outside the option and trust a partial experiment. CUE-040 requires a late bad clip to reject the whole run.

## Interface

Use cue.Run. Check each executed take and room call, including an invalid stand-alone clip after an otherwise valid option, before publishing anything.

## Added

## Modified

## Removed

## Decisions
## Provenance

- evals 2026-12-22T04:45:32.743522Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=57 failing=1 passing=56

