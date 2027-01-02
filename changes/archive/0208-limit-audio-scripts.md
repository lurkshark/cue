---
fixes:
    - CUE-387
    - CUE-395
module: cue
phase: applied
run: 20270102T004412-ba010fd7a5a6cf299b896c95
---

## Motivation

The design promises that every script has finite limits, and agents rely on them to get an answer back. Audio work escapes them. One measurement ran for 35 seconds under the 15-second limit, and over MCP it continued after the client canceled the call.

## Interface

Decoding, mixing, analyzing and listening in a script count toward its time limit. Two things stay outside it, as now: waiting for the catalog, and the one read that checks an added take, sound or reference.

When time runs out, `LIMIT_EXCEEDED` names `time`, and also `cue check` or `cue render` if either can do the work. Audio that is too complex to read names `memory`. Ending a run with Ctrl-C and canceling an MCP call both stop the audio work too.

## Added

### CUE-669
When a script reaches its time limit or its caller cancels it, its audio work MUST stop within a second. The run saves no change and returns no audio.

## Modified

## Removed

## Decisions

## Notes

`pauseAudioClock` in `packages/cue/internal/scripthost/host.go` stops the clock around most audio operations. Keep the pause only for the exceptions above. `audioReadOptions` in `passage_audio.go` checks the limits only when source audio is decoded, so pass the run's context to `packages/mix`, which can be canceled after the change `stop-audio-reads`.

Cases that ran past the limit at `395386e`:

- `review.analyze(audio.silence(...))` with a very long silence
- `repeat` with a very large count, followed by `listen`
- `a = a.mix(a)` repeated 18 to 30 times, followed by `listen`

Lower the limits with `CUE_HOST_LIMITS` to keep the tests fast. As a control, a ten-second clip near the end of an hour of audio still works within the default limits (CUE-481), and adding an hour-long file still works (CUE-453). For MCP, cancel a call and check that the next one is answered promptly.

Fail-first evidence from the CGO-disabled offline Cue evals:

- CUE-387 returned `SCRIPT_ERROR` for a mix that exceeded the audio reader's working-memory limit. The eval expects `LIMIT_EXCEEDED` with `memory_bytes`.
- CUE-395 let both generated silence and a retained recording finish analysis under a 50 ms budget. Both runs returned audio and saved their staged candidate. The retained-recording eval also checks for an applicable command in the time-limit diagnostic.
- CUE-669 let a two-million-frame repeat return audio and save a change after its budget elapsed. The MCP server answered the canceled call and its follow-up, then continued processing audio. It used 2.35 seconds of CPU against the test's 1.30-second allowance.

The CLI interrupt, catalog wait, hour-long recording validation, and late ten-second playback and measurement controls passed on the same run.

The implementation connects script cancellation to audio reads through `mix.ReadOptions.Context`, including analysis, playback, and mastering. Named-file intake validates the input's format and digest before the script can use it as audio. It decodes no PCM during this check, and caller cancellation can stop the check. Charging this input validation to the script led to an intermittent failure of the 100 ms long-sound control during parallel verification.

The focused offline evals passed for retained and generated audio timeouts, repeated playback, working-memory limits, Ctrl-C, and MCP cancellation. The long recording, long sound, and late-clip controls also passed in the focused run.
## Provenance

- evals 2027-01-02T00:50:56.397192272Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1220 failing=6 passing=1214
- audit 2027-01-02T00:51:37.941198548Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T01:04:17.923672109Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1220 failing=0 passing=1220

## Audit

No findings; checked CUE-669, CUE-387, CUE-395
