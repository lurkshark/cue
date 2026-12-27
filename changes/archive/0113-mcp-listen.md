---
module: cue
phase: applied
run: 20261227T223152-c854c3762a9b8eca4b676093
---

## Motivation

An agent must be able to hear a performance, not only receive a file. A command can print text, so a model that accepts audio still cannot hear what `cue listen` returns. The design says that an audio-capable transport can attach media. The Model Context Protocol (MCP) is that transport: a tool result can carry audio, and a client passes it to the model.

## Interface

`cue mcp` serves MCP over stdin and stdout until its input closes, then exits with status 0. It offers one tool, `listen`:

- `args`: the Cue arguments as an array of strings, without `cue`. For example, `["listen", "take:01", "--stereo"]`.
- `stdin`: optional text for a command that reads `-`.

The tool runs `listen`, `review`, `compare`, `reel` and `audition`. Paths and project discovery start from the directory where the server started, and `--project PATH` works as usual.

`cue help mcp` shows how to add the server to a client.

`MCP_PLAYBACK_ONLY`: the tool refused a command or option that does more than play audio.

## Added

### CUE-256
`cue mcp` MUST complete MCP initialization, list the `listen` tool with a description and input schema, and answer calls until its input closes. Stdout carries only protocol messages. A failed call leaves the server ready for the next one.

### CUE-257
A successful call MUST return the command's JSON result as text, followed by one `audio/wav` content item for each `audio_url` in the result, in the same order. Each item holds exactly the WAV at that URL. A result without `audio_url` returns text alone.

### CUE-258
The text MUST match what the same command prints. A command failure returns a tool error with the command's error JSON. The tool accepts returned `next_args` and `listen_args` unchanged, and treats `--out <path>` with that literal placeholder as absent.

### CUE-259
The tool MUST refuse other commands, `review --heard`, `--max-bytes` and any `--out` with a real path. It fails with `MCP_PLAYBACK_ONLY`, names the `cue` command to run instead, and changes nothing. No call through the tool changes a project's revision or records that anyone listened.

## Modified

## Removed

## Decisions

- Return the command JSON without its terminal newline. Attach audio directly from the per-call playback writer so the server never follows arbitrary file URLs from project data.

## Notes

Needs the change that returns playback as a file, including playing a handle without `--out`.

`go.mod` already includes `github.com/modelcontextprotocol/go-sdk`. Its `IOTransport` accepts the reader and writer that `RunWith` receives, so evals can drive the server through pipes in one process. A scratch server built this way answered the official TypeScript client.

The tool only plays audio so that a client can approve it once. Orders, grants and edits stay on the command line, where the client can ask about each one. Mark the tool read-only in its annotations.

Clients differ in what they do with audio. Codex passes it to a model that accepts audio and otherwise replaces it with a short text note. For that reason the text result keeps the file URL. `cue help mcp` should say that the agent hears audio only if its model accepts it.

Playback pages already limit a result to about 1 MB of encoded audio, so the server needs no limit of its own.

- CUE-256 through CUE-259 all reached the current command boundary, which closed the pipe with USAGE instead of initializing MCP. Implement the server under packages/cue/internal/entry alongside run.go, playback_files.go and help.go.
## Audit

No findings; checked CUE-256, CUE-257, CUE-258, CUE-259
## Provenance

- evals 2026-12-27T22:36:06.316203622Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1593 failing=4 passing=1589
- audit 2026-12-27T22:36:26.492906024Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-27T22:40:46.741086656Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1593 failing=0 passing=1593

