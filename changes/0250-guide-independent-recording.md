---
module: cue
---

## Motivation

A second session must be able to finish a hybrid production from embedded guidance alone, including ordering, selecting and placing a shared score without paying for it twice.

## Interface

Extend `cue next`, `cue help record` and `cue help assemble` with hybrid and score guidance. Follow the established priority and output size rules. Use synthetic examples, explicit required inputs and runnable Starlark. Keep the agent's recording choices separate from spending and approval.

## Added

### new:guide-piece-order
For a missing generated piece guidance MUST lead from a committed brief to compilation, a single matching order, budget or grant when needed, submission, collection and audition. Reuse existing pending work. Offer selection or reuse of suitable audio before purchase. For a piece needed by multiple scenes suggest one piece order. Selection is explicit. Name the responsible producer for spending steps.

### new:guide-rendition
For another rendition of the same brief, guidance MUST show a new seed where the route supports it and otherwise explain that the brief must change.

### new:guide-short-use
Guidance for a short entrance MUST explain per-track pricing and the difference between generating and trimming. Offer an existing piece or import before proposing a longer track. Do not silently extend the target. Help must show how to place one selected piece twice with different timing and inspect the result.

### new:hybrid-walkthrough
Embedded help MUST demonstrate a performance with embedded effects, separate ambience and a reusable score. Give offline examples for imports, replacement and stem inspection. Clearly label the paid route and its prerequisites for each provider. Help and status distinguish missing credentials, unsupported settings and unresolved placements without exposing secrets.

## Modified

## Removed

## Decisions

## Notes

Follow printed steps in fresh processes for an imported theme and separately for each injected provider. Include isolated dialogue, unknown imported contents, missing references, insufficient funds, unavailable routes and unscored scenes. Confirm retrieval never counts as listening. Compare MCP and CLI previews. Replace one rain bed and then one equal-length theme at fixed positions. Only the required jobs change, unscored audio survives the theme replacement, and the delivery shows one purchase for two uses. After equivalent coverage passes, check for leftover layout dispatch, preset APIs, fixtures and stale examples. Coordinate the protected design and README refresh separately. Run `go vet ./...` and `fireweed ci` offline on a full clone with Go 1.26, `CGO_ENABLED=0` and provider keys unset.
