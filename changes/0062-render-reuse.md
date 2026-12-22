---
module: cue
---

## Motivation

Repeated full renders made auditioning a small level adjustment expensive on Satampra.

## Interface

cue cache [--verify|--clear], cue program --check, CUE_NO_CACHE=1. Report dry chapter hits, misses and verified bytes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 10, 11.

## Added

### new:render-reuse-cache
An identical second render in a fresh process MUST reuse verified artifacts without decoding every unchanged source. Key on exact media, edits, settings and renderer version. Recompute changed dependencies. The bypass path MUST independently reproduce complete output and chapter hashes.

### new:render-reuse-corruption
Verify MUST report corrupted entries. A hit with missing or corrupted data MUST recompute safely. Clear MUST affect only replaceable cache in the selected scope, never a delivery, original, proposal or ledger. Refuse destructive traversal and linked targets.

## Modified

## Removed

## Decisions
