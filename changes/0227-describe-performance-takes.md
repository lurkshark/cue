---
module: cue
---

## Motivation

A producer needs to know whether a supplied take is dry speech or a whole soundscape. Changing the project later cannot separate the sounds already recorded.

## Interface

Expose `take.contents` with `kind` (dialogue, mixed or unknown) and the embedded cue IDs in recorded order. Accept `contents=` on performance imports, with `dialogue`, `unknown` or a nonempty list of embedded effect and ambience IDs. Record what was declared or requested. This is evidence of intent, never a claim about what was heard.

## Added

### new:declare-performance
An imported performance MUST default to unknown. A list declares mixed content and must name distinct effects or ambience in that scene. Reject an invalid declaration or a declaration on another job, naming the offending field. Reusing an ID with conflicting contents cannot relabel the first take.

### new:freeze-performance
A generated performance MUST expose its requested embedded cues and their original IDs even after edits, route changes and reselection. Report mixed for any embedded sounds and dialogue otherwise. A later delivery uses the frozen order inputs. Take inspection and copy preserve this information without decoding.

## Modified

## Removed

## Decisions

## Notes

Use generated and imported takes with identical audio, then change the script and inspect both after restart. Check a delayed arrival after editing and a copied project. Keep imported provenance and the existing first scene take rule.
