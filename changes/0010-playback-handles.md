---
module: cue
---

## Motivation

Some audio tools accept paths while others accept inline media. A small response must allow a later ranged fetch.

## Interface

cue listen HANDLE [START_MS END_MS] --out FILE, cue show HANDLE. Use a standalone file that exceeds the inline budget.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 7.

## Added

### new:playback-handles-handle
A returned handle MUST remain usable on a later invocation through its stated lifetime. Show source digest, stage, time origin, length and expiry without media. A partial stereo export MUST equal the corresponding part of a full stereo export.

### new:playback-handles-expired
After expiry or a source replacement, retrieving an unfrozen handle MUST fail with a specific expiry or stale-source recovery action rather than substituting different audio. Reject an arbitrary path masquerading as a handle and never overwrite a requested output.

## Modified

## Removed

## Decisions
