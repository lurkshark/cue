---
module: cue
---

## Motivation

Conflicting creative requests call for independent alternatives with shared immutable media.

## Interface

cue run --save NAME FILE, cue show revision:NAME. Produce a separately discoverable local project usable by the same CLI.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### new:save-working-copy-branch
Explicit save MUST create a named copy with staged local content, frozen provenance and reusable audio while preserving its parent. A new process MUST discover the copy as its own project. Further edits, choices, hearing notes and approvals in either copy cannot alter the other. No inherited live grant or duplicated spendable balance.

### new:save-working-copy-safe-copy
Reject existing names, invalid paths, conflicting modes and failed or canceled recipes without publishing partial copies. Reading immutable data from the copy MUST remain possible when working independently of parent state. Exclude temporary previews, credentials and disposable caches.

## Modified

## Removed

## Decisions
