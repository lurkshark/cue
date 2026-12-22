---
module: cue
---

## Motivation

The agent and producer need an editable brief without two competing sources of truth.

## Interface

cue export REF PATH; cue import document PATH --id brief --base REV; cue history REF. Support brief, scene and voice text exports.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### new:document-exchange-checkout
Export MUST write the committed Markdown brief or round-trippable JSON card or scene to a fresh caller path and return its base revision. Editing that copy alone leaves the project unchanged. Refuse overwrites, protected project paths and path escapes through links.

### new:document-exchange-exchange
Import MUST atomically replace the long-form brief at an exact base, preserving structured intake facts, strategy, policy and unrelated documents. Reject stale, empty or malformed input. history MUST identify old and new revisions and show REF --at REV MUST recover prior content.

## Modified

## Removed

## Decisions
