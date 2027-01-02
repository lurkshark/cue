---
bases:
    CUE-582: 12af81ca
    CUE-592: c9489e01
    CUE-610: e7c3761c
module: cue
---

## Motivation

A producer can commission a theme before placing it. A later scene reorder must not break the grant, and revising the music must not authorize a different purchase.

## Interface

Accept compiled project pieces in `production.order` alongside existing recording jobs. Use a typed project piece target across frozen orders, grant inspection, receipts and recovery. Keep scene and audition targets intact. Until a route supports submission, refuse it before taking a hold. Never offer a submission command for an unavailable route.

## Added

### new:order-piece
A piece part MUST identify its piece independently of scenes. Freeze the exact submitted prompt, provider, model, supplier where applicable, format, requested duration, any seed, digest, unit rate, billing basis, estimate and price availability. Group identical requests into one part, retaining the first target and listing other uses. A changed staged request returns an estimate without an order ID. An unsuccessful run retains no order.

### new:piece-grant
Grant and submission eligibility MUST compare each frozen piece against committed generation inputs, using the seed frozen in that part. Placement edits and scene retirement alone leave the part current. A changed route, brief, length or format prevents sending that part without invalidating unrelated valid parts. Never silently retarget a stale first occurrence to a duplicate. A replacement needs a new order and grant.

### new:piece-reserve
A piece MUST follow the order budget, expiry and per-part hold rules. Require a positive `--unpriced` reserve for each unpriced part. Show the same totals in scripts and commands. Keep ordinary restrictions on pending work, unsettled charges and damaged paid audio, including explicit replacement. Preparing, reading and granting a piece never contact a provider.

### new:piece-retake
When an issue cites audio of a linked score take or its track, choosing `regenerate` MUST apply to that piece and leave the scene's performance alone. A grant for a changed request of that piece, such as a revised brief or a new seed, follows the retake rules of CUE-610 across every scene that uses the piece. Inspection names the issue, piece and earlier take. An issue that cites a mix keeps applying to the performance.

## Modified

### CUE-610
While an issue's `regenerate` choice is open, a part that records that performance or piece again MUST be sent only if the grant was given under that choice, the request differs from the earlier recording's, and no other retake for that choice is open or delivered. Under the delegated and consultative policies the choice MUST be the producer's. A choice that changed after the grant stops only that part.

### CUE-582
An order MUST freeze the model, provider, exact text, references and generation controls of each part. A part has a stable ID and a scene job, audition or project piece target. Repeated requests form a single part. The first occurrence supplies its frozen target and references across inspection and later project edits.

### CUE-592
A part MUST become `recorded` only after complete audio is stored, decodes and is nonsilent, judging bytes independently of content type. Only a scene job may auto-select its first recording, and only for a still-current request subject to the fal late-collection exception. Keep every other recording available without replacing any selection. Piece recordings always require explicit selection.

## Removed

## Removed decisions

- orders-and-grants: The first occurrence of a request digest supplies the part's scene, job, and references. The part keeps that identity when the order is inspected later.

## Decisions

## Notes

Mix a piece with a dialogue part and two repeated uses. Exercise grant replacement, unpriced and expired orders, provider switching after grant, staged edits and rollback. For a retake, cover an agent's choice under the delegated policy, an unchanged request, a second retake and a choice changed after the grant. Check that a dialogue part in the same order stays eligible. Use public order inspection and eligibility here. Exercise actual transmission on the route changes.
