---
module: cue
---

## Motivation

The two previous module changes give `cue` what it was missing from `providers` and `store`. `cue` can now drop the code that made up for it. Until then, a provider rule and two storage rules exist in two places and can drift apart.

## Interface

No visible change. Every command keeps its output, error codes, messages, hints and files.

## Added

## Modified

## Removed

## Decisions

## Notes

Needs the changes that complete provider failures and add directory publishing. Remove these:

- `billingEvidenceTransport` and `checkMissingBillingRecord` in `entry/spend_settlement.go`. Take both facts about a 404 from the module's failure.
- `wireReferenceProblem` in `project/wire_job.go`. Stop passing names for references, and use the position to find the voice. The subject stays the voice, or the job when there are too many references.
- `syncMediaDirectory` in `project/kept_delivery.go`. Publish the staged delivery with the module.
- `checkCacheFile` in `project/program_cache.go` and the three `program_cache_links_*.go` files. `clearProgramCache` must still check every file before it deletes the first one.

Keep the case in `fetchOpenRouterCost` that makes a timeout neither retryable nor open to manual settlement.

A scratch version with all these changes passed every `cue` eval case, and it built for macOS and Windows.
