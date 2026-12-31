---
module: cue
---

## Motivation

Spending outside Cue, such as in a provider's playground, uses up the same money. The budget should know about it.

## Interface

`cue attest charge PROVIDER:GENERATION_ID MICROS --reason TEXT` records a charge that belongs to no order. `project.budget()` lists these in `external_charges`.

## Added

### new:was-cue-287
An outside charge MUST add to the confirmed charges and reduce what is available, without a hold, a grant or a take. Zero is valid.

### new:was-cue-288
Each provider and generation ID MUST count once. The same amount again changes nothing, and another amount fails with `CHARGE_CONFLICT`.

### new:was-cue-289
If the ID belongs to a part of one of the project's orders, the command MUST fail with `CHARGE_BELONGS_TO_PART` and name the part.

### new:was-cue-309
If a part later turns out to have an ID that was reported as an outside charge, the part alone MUST count. The outside charge leaves the totals and the list, and the part is settled in the usual way.

## Modified

## Removed

## Decisions

- A charge from outside Cue is the amount the caller reports after checking with the provider. Cue doesn't look it up.

- If a job and an outside charge describe the same provider request, count only the job. It has the hold, the request and a cost that Cue can look up.

## Notes
