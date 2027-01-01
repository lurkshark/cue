---
module: cue
fixes:
  - CUE-401
  - CUE-405
---

## Motivation

A script collecting references for the next review gets a take in place of an issue, and nulls for orders and parts. It cannot pass the issue reference to `cue next` or use the returned part identity to reconcile a charge. Default summaries also include long hashes that the script never requested.

## Interface

Use each saved object's own `ref` and `revision` consistently in `report`, `cue eval`, `summary()` and selected columns. An issue identifies itself as `issue:ID` and keeps its evidence source separately addressable. A saved order and its parts use their existing order and part IDs. Preserve the existing `id` fields, state, prices, remedy choices and access to the exact recording evidence.

Leave digests out of default object summaries, including nested parts and generation references. Keep explicit access to the frozen request digest, references and evidence. An estimate without an ID remains unaddressable.

## Added

## Modified

## Removed

## Decisions

## Notes

Reproduced at `395386e`. File issue `signal` against `take:duplicate` and prepare a one-part order with a permitted reference. Evaluate each collection with `.summary(fields=["ref", "revision"])`.

| Collection | Observed row |
| --- | --- |
| `project.issues` | `["take:duplicate", null]` |
| `project.orders` | `[null, "revision_…"]` |
| `project.orders[0].parts` | `[null, null]` |

The default issue includes `audio_sha256`. The default order includes `request_digest` and the attachment digest. Compare single objects and collection rows across a restart. Use the returned references in the relevant lookups and verify that `part.request.digest` and `part.request.references` still expose the frozen values.
