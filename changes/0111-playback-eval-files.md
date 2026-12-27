---
module: cue
eval_fix:
    - CUE-023
    - CUE-025
    - CUE-033
    - CUE-171
    - CUE-172
    - CUE-209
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
