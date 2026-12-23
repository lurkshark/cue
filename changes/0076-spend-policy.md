---
module: cue
phase: impl
run: 20261223T062721-7fcf5059403455bbd6d6e325
---

## Motivation

A saved project and a good script confer no permission to purchase audio.

## Interface

cue budget [--set MICROS], cue grant QUOTE --reserve MICROS --expires UTC --reason TEXT, cue jobs. Keep issuance on a trusted command path outside scripts.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### CUE-188
Persist nonnegative cumulative project limit in integer USD micros, default zero. Show confirmed, held, unreserved unknowns, available, pending and overrun separately across restarts. Setting zero MUST stop future purchases without deleting charges or unsettled holds. Reject overflow, negative and fractional values.

### CUE-189
A grant MUST bind project, request digest, provider, exact permitted attachments, amount, reason and expiry. Reject stale or foreign quotes, insufficient reservation, expired grants or missing authority. Require explicit acknowledgment of unknown rates. Creating a grant alone never initiates an attempt. Expose no grant-minting or submission capability to hosted code. Bind each attachment to its permission revision independently of the audio digest. Saved copies inherit no usable grant or budget.

## Modified

## Removed

## Decisions

- The budget receipt uses top-level `confirmed_micros`, `overrun_micros`, `pending`, and `unreserved_unknowns` alongside the existing limit, held, and available field decisions. Pending counts unsettled attempts, unreserved unknowns counts those without a hold, and overrun sums the excess of settled charges over their respective holds.
- Spend operations preserve the content revision. Issuing a grant leaves the available balance and job ledger intact. Available micros floor at zero after deducting confirmed charges and outstanding holds from the limit.
- The grant receipt identifies the project and returns `id`, `request_digest`, `provider`, `reserve_micros`, `reason`, `expires_at` in Unix milliseconds, and the quote's ordered `references` with a separate `permission_revision` on each. Grant deadlines use RFC 3339 UTC input and are exclusive. Submission at an expired grant's deadline reports `GRANT_EXPIRED` with that grant ID as the subject.
- `cue estimate SCENE --unknown-rate` lets a caller treat otherwise eligible exact requests as having no usable price, while ordinary estimates keep their historical pricing and out-of-range requests stay ineligible. Grants for these quotes require `--ack-unknown-rate` and a positive explicit reservation.
- `cue jobs` exposes the project's attempts in `jobs`. Each attempt has its showable job reference in `ref`.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(188|189)_' -count=1 -v` compiled and reached seven expected fail-first cases for the two assigned IDs. Valid `budget` and `budget --set` calls returned `USAGE`, as did the unknown-rate estimate. Two cases skipped at the existing public-command availability check because `submit` has yet to land.
- Temporary public-boundary fixture checks passed for matching request digests across projects and saved copies, a fal quote with permitted WAVs, and quote reporting during hosted apply. The retained evals use synthetic WAVs, a fixed clock, offline transports, and a local MP3 for the deferred settlement case.
- The preserved-charge and unsettled-hold case exercises zero-limit submission after the public `submit` and `charge` commands become available. The expiry and foreign-grant submission checks also depend on `submit`. This phase can observe the empty unreserved-unknown count through public commands.
- Implementation can add command dispatch and help in disposable `packages/cue/internal/entry/run.go` and `help.go`, with a spend handler beside `recording_quotes.go`. The disposable project package has `catalog.go` for durable state, `recording_quotes.go` and `recording_quote_store.go` for price and quote pins, `generation_reference.go` for permission revisions, and `save_catalog.go` for copy isolation. The retained facade compiles and already supplies the clock and transport, so no stub is needed.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify spend-policy` passed the evals phase with 1,194 passing cases, 7 expected fail-first cases, and 7 skips. Fireweed reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
## Audit

No findings; checked CUE-188, CUE-189
## Provenance

- evals 2026-12-23T06:37:57.397363Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1208 failing=7 passing=1194
- audit 2026-12-23T06:38:30.474941Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0

