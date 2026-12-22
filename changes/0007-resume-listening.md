---
module: cue
---

## Motivation

A new director needs the previous observation and the first passage still unheard. Design section 7 separates playback, explicit reports and approval.

## Interface

Use cue.Run after take import. One take is immutable. The review response supplies note_args for the played interval with a NOTE placeholder. Ranges use half-open source frames. Never infer listening or approval.

## Added

### new:note
`cue review take:performance --heard START END --note TEXT --revision REV` from review note_args MUST record the listener's nonblank observation at the current revision without changing it. Return exit 0 with project, revision and source sha256. Reopened next MUST include that identity and last_note with start_frame, end_frame and text for the latest report on this revision. Earlier revisions give no coverage.

### new:resume
For reported ranges next MUST return heard_frames counting the union once, coverage partial and review next_args starting at the earliest uncovered frame, ending at the next covered frame, ten seconds or EOF, whichever comes first. With full coverage return coverage complete, no next_args and guidance distinguishing coverage from approval. Retrieval MUST leave reported progress unchanged.

### new:reject-note
A stale revision MUST return STALE_PROJECT. Negative, nonnumeric, reversed, empty or out-of-bounds intervals return INVALID_RANGE. Whitespace-only text returns INVALID_NOTE. All three diagnostics MUST be in error.code with nonzero exit and preserve next.

## Modified

## Removed

## Decisions
