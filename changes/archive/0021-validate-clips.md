---
fixes:
    - CUE-040
module: cue
phase: applied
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
## Audit

No findings; checked CUE-040
## Provenance

- evals 2026-12-22T04:45:32.743522Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=57 failing=1 passing=56
- audit 2026-12-22T04:45:57.091974Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T04:46:25.006313Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=57 failing=0 passing=57

