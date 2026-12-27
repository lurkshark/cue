---
eval_fix:
    - CUE-023
    - CUE-025
    - CUE-033
    - CUE-171
    - CUE-172
    - CUE-209
module: cue
phase: applied
run: 20261227T221731-c18cd934531a188a272e073c
---

## Motivation

The next change lets Cue return playback as a file, because inline audio fills an agent's context. The specs promise a playable WAV in `audio_url` and do not say how that URL carries it. The evals accept only an inline `data:` URL, so they would reject the correct new behavior.

## Interface

## Added

## Modified

## Removed

## Decisions

## Notes

These corrections pass on the current code and on a scratch copy that returns files:

- `listenAudioURL` in `listening_bridge_test.go` is the shared helper that nearly every playback eval uses. Let it also read a `file://` URL. Parse the URL so that escaped characters in the path work. Keep the strict check on inline data.
- The CUE-025 budget eval takes its byte limit from a response with no limit. Take it from a response with a large `--max-bytes` value, which stays inline.
- The CUE-033 eval compares whole comparison responses from processes with different cache directories. Compare the decoded audio of each clip and keep every other field exact.
- `assertReusePlayback` in `request_reuse_test.go` and the timing example in `agent_discovery_test.go` check for the `data:` prefix. Decode the WAV through `listenAudioURL`.
## Audit

No findings; checked CUE-023, CUE-025, CUE-033, CUE-171, CUE-172, CUE-209
## Provenance

- evals 2026-12-27T22:21:52.652006273Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1583 failing=0 passing=1583
- audit 2026-12-27T22:22:32.390949215Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T22:22:38.003290123Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1583 failing=0 passing=1583

