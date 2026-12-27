---
module: cue
---

## Motivation

An agent must be able to listen without filling its context with encoded audio. Three seconds of compact playback prints 128 KB of base64, and three seconds of stereo prints 768 KB. The design says that playback returns a handle, label, range, duration and source identity unless the receiving transport's byte limit is known. Today the whole recording goes to stdout by default.

An agent also cannot play a handle directly. `cue review` returns a handle, and `cue listen HANDLE` fails until the agent invents a file name for `--out`.

## Interface

Every command that returns `audio_url` now returns a `file://` URL to a WAV that Cue saved, in place of the audio itself. This covers `listen`, `compare`, `reel` and `audition`. Page boundaries, audio formats and all other fields stay the same.

`cue listen ... --max-bytes N` still returns the audio inline within that limit. `--out` still writes to the path the agent chooses.

`cue listen HANDLE [START_MS END_MS]` works without `--out`. A long excerpt plays in parts.

`PLAYBACK_STORE_FAILED`: Cue has no directory where it can save playback.

## Added

### new:playback-file
Without `--max-bytes` or `--out`, a command that plays audio MUST save each WAV and return its absolute `file://` URL in `audio_url`. The file holds the same audio as the inline response for that request. With `--max-bytes`, `listen` returns inline audio as before.

### new:play-handle
`cue listen HANDLE` without `--out` MUST play the handle's excerpt in its selected format, in parts of at most 20 seconds of compact or 3500 ms of stereo audio. `next_args` continues until every frame has played. Optional times select part of the excerpt. Expired, stale and wrong-project handles fail as they do with `--out`.

### new:playback-file-lifetime
A playback file MUST stay available for at least one hour after Cue last returned it. Playing the same audio again returns the same URL. Later playback deletes files past their hour. Cue never deletes a file written with `--out`.

### new:playback-file-location
Cue MUST save playback in its user cache directory, readable only by the user. If that directory is unavailable, use a private directory under the system's temporary directory. If neither works, fail with `PLAYBACK_STORE_FAILED` and recommend setting `XDG_CACHE_HOME`.

## Modified

## Removed

## Decisions

## Notes

Needs the change that lets the evals read playback from a file. With those corrections, a scratch copy of this change passes every existing eval.

The temporary directory matters in practice. Agent sandboxes often allow writes only to the workspace and the temporary directory. Many evals also run without `HOME` or `XDG_CACHE_HOME`. Use one fixed directory per user there and refuse it if someone else owns it, because the temporary directory can be shared.

Naming files by digest gives the same URL for the same audio. Write to a temporary name and rename, since several commands can play the same audio at once. Use the injected clock for the lifetime.

A handle from `cue run` can cover 120 seconds of stereo, which is a 23 MB file. That is why handles play in parts.

Keep the current page sizes and keep the point at which `audition` switches from audio to handles. The change that adds the MCP server relies on them to limit the size of one response.

Update the help for each command and the guidance that tells the agent to replace `<path>`.
