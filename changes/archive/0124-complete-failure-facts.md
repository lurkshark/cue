---
bases:
    PRV-003: 87c4fc2a
    PRV-014: 012f1068
module: providers
phase: applied
run: 20261228T085017-885a89d4dbf87f8a15eb00bc
---

## Motivation

`cue` should be able to act on a provider failure without examining the reply again or reading the message text. Two failures don't allow that yet.

- **Missing charges.** An HTTP 404 lets the user settle a charge by hand, because it shows that OpenRouter has no record. That needs the whole reply. The module decides from the status alone, so `cue` wraps the transport and reads the body itself first.
- **Reference limits.** The error names the reference only in its message. `cue` compares that message with each voice's name to find the right one, which would break if the wording changed.

## Interface

A failure has a new field for the position of the reference that broke a limit, starting at 1. It is zero for every other failure.

## Added

## Modified

### PRV-003
A fal request with more than six references, a reference outside 2 to 30 seconds, or a WAV over 15,000,000 bytes MUST return no body and an error. The error carries the position of the first reference that broke a limit, starting at 1, or no position if there were too many. If the caller named that reference, the message includes the name.

### PRV-014
A failed charge lookup MUST say whether a later attempt could succeed: HTTP 404, 429, 500, 502, 503, 504, or a matching record whose cost is still absent or null. Separately, it MUST say whether the provider answered without a usable cost: HTTP 404, no record, or a matching record with an unusable cost. HTTP 404 counts only if its whole body arrives within the usual limits. A record for another generation, repeated fields and malformed JSON are neither.

## Removed

## Decisions

## Removed decisions

- provider-exchanges: If a fal reference has no name, a limit error identifies it by its position, starting at 1.

## Notes

`cue` still depends on the current message for a named reference, `Reference "NAME": ` followed by the problem. Keep it exactly. For a reference without a name, return the problem alone. A later change makes `cue` stop passing names and use the position.

A 404 body that is cut off, late or over 1 MiB gets the same code and message as an HTTP 200 body with that problem: `OPENROUTER_BILLING_UNAVAILABLE`, `OPENROUTER_BILLING_TIMEOUT` or `OPENROUTER_INVALID_COST`. A complete one keeps `The OpenRouter billing endpoint returned HTTP 404.` The body doesn't have to be JSON.

A scratch version changed about 30 lines in `billing.go`, `body.go` and `client.go`. The provider evals passed, and so did `cue`'s billing and fal evals with `cue` unchanged.

The focused evals failed before implementation. PRV-003 lacked Failure.ReferencePosition, and PRV-014 treated short and unreadable bodies as complete and returned the generic 404 diagnostic for late or oversized bodies. The field and classification belong in internal/exchange/{client,body,billing}.go.

Implementation passed the focused PRV-003 and PRV-014 evals. Full `fireweed verify complete-failure-facts` passed the provider and dependent `cue` evals and boundary checks.

## Provenance

- evals 2026-12-28T08:51:02.919110628Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=241 failing=15 passing=226
- audit 2026-12-28T08:51:36.578982641Z agent=sh fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-28T08:57:42.594035933Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1861 failing=0 passing=1861

## Audit

No findings; checked PRV-003, PRV-014
