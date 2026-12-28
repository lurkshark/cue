---
module: cue
phase: applied
run: 20261228T090539-e686806aa0fa477845376fba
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

Focused billing, fal, recovery and cache evals passed. A CLI comparison before and after the refactor confirmed identical cache refusal codes, messages and hints for symlinks, hard links and directories. In each case the earlier valid entry and the retained file stayed intact. Clearing succeeded once the unsafe entry was removed.

Go vet and CGO-disabled builds for Linux, macOS and Windows passed.
## Provenance

- impl 2026-12-28T09:10:59.791983159Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1620 failing=0 passing=1620

