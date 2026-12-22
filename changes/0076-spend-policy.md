---
module: cue
---

## Motivation

A saved project and a good script confer no permission to purchase audio.

## Interface

cue budget [--set MICROS], cue grant QUOTE --reserve MICROS --expires UTC --reason TEXT, cue jobs. Keep issuance on a trusted command path outside scripts.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### new:spend-policy-ledger
Persist nonnegative cumulative project limit in integer USD micros, default zero. Show confirmed, held, unreserved unknowns, available, pending and overrun separately across restarts. Setting zero MUST stop future purchases without deleting charges or unsettled holds. Reject overflow, negative and fractional values.

### new:spend-policy-grant
A grant MUST bind project, request digest, provider, exact permitted attachments, amount, reason and expiry. Reject stale or foreign quotes, insufficient reservation, expired grants or missing authority. Require explicit acknowledgment of unknown rates. Creating a grant alone never initiates an attempt. Expose no grant-minting or submission capability to hosted code. Bind each attachment to its permission revision independently of the audio digest. Saved copies inherit no usable grant or budget.

## Modified

## Removed

## Decisions
