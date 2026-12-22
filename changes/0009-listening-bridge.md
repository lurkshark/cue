---
module: cue
---

## Motivation

Spoken takes exceeded the receiving agent's tool limit. Short playback must preserve identity and stereo when requested.

## Interface

cue listen FILE [START_MS END_MS] [--compact|--stereo] [--part N] [--out NEW.wav] [--max-bytes N].

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:listening-bridge-interval
listen MUST decode valid half-open windows, return source identity, actual frame interval, duration and label. --out writes a new playable WAV, never overwrites. Reject invalid bounds and conflicting flags without a partial file. Preserve exact samples from a 48 kHz stereo PCM16 master in stereo mode. Include a brief reminder to choose a remedy under the applicable policy before correcting a defect. Playback grants no approval. Standalone listening requires no project.

### new:listening-bridge-compact
Default compact playback MUST return a bounded 16 kHz mono PCM WAV audio_url up to 20 seconds with declared mix method. If averaging cancels an active stereo signal use a stronger channel and disclose it. Preserve a quiet ending rather than normalizing it away.

### new:listening-bridge-transport
Stereo parts MUST cover the requested range in ordered contiguous windows of at most 3500 ms. Honor supplied whole-response byte budgets including encoding and metadata by shortening with continuation or returning a recoverable handle. For impossibly small limits return a size error. Never emit truncated base64 or silently omit a tail.

## Modified

## Removed

## Decisions
