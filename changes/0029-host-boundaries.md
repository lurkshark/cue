---
module: cue
---

## Motivation

A producer's source and an imported recipe are untrusted data until explicitly invoked.

## Interface

cue run, cue eval, cue show PAGE. Expose actual limits in cue api limits.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:host-boundaries-isolation
The runtime MUST expose no ambient filesystem, process, environment, credentials, network, database, arbitrary load or implicit module execution. Reject capability misuse with a structured failure. Evaluate script strings as data except the explicit program input. eval MUST reject mutation and output effects.

### new:host-boundaries-limits
Enforce finite documented limits on program and argument bytes, interpreter steps, result size and execution time. Host work MUST debit decoded frames, scratch, graph and audio budgets as corresponding functions land. On exhaustion return LIMIT_EXCEEDED and leave no committed work. Supply a deterministic way to exercise small limits.

### new:host-boundaries-continuations
Large reports MUST return bounded summaries, requested fields, total and omitted counts and a snapshot-bound continuation. show MUST page the same results without leakage after a project switch. Expired pages return a rerun action. No implicit encoded media.

## Modified

## Removed

## Decisions
