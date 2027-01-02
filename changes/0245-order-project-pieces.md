---
bases:
    CUE-582: 12af81ca
module: cue
---

## Motivation

A producer can commission a theme before placing it. A later scene reorder must not break the grant, and revising the music must not authorize a different purchase.

## Interface

Accept compiled project pieces in `production.order` alongside existing recording jobs. Use a typed project piece target across frozen orders, grant inspection, receipts and recovery. Keep scene and audition targets intact. Until a route supports submission, refuse it before taking a hold. Never offer a submission command for an unavailable route.

## Added

### new:order-piece
A piece part MUST identify its piece independently of scenes. Freeze the exact submitted prompt, provider, model, supplier where applicable, format, digest, estimate and price availability. Group identical requests into one part, retaining the first target and listing other uses. A changed staged request returns an estimate without an order ID. An unsuccessful run retains no order.

### new:piece-grant
Grant and submission eligibility MUST compare each frozen piece against committed generation inputs. Placement edits and scene retirement alone leave the part current. A changed route, brief, length or format prevents sending that part without invalidating unrelated valid parts. Existing grants never authorize a replacement order.

### new:piece-reserve
A piece MUST follow the exact order budget, expiry, per-part hold and explicit unpriced reserve rules. Show the same totals in scripts and commands. Keep ordinary restrictions on pending work, unsettled charges and damaged paid audio, including explicit replacement. Preparing, reading and granting a piece never contact a provider.

## Modified

### CUE-582
An order MUST freeze the model, provider, exact text, references and generation controls of each part. A part has a stable ID and a scene job, audition or project piece target. Repeated requests form a single part. The first occurrence supplies its frozen target and references across inspection and later project edits.

## Removed

## Removed decisions

- orders-and-grants: The first occurrence of a request digest supplies the part's scene, job, and references. The part keeps that identity when the order is inspected later.

## Decisions

## Notes

Mix a piece with a dialogue part and two repeated uses. Exercise grant replacement, unpriced and expired orders, provider switching after grant, staged edits and rollback. Use public order inspection and eligibility here. Exercise actual transmission on the route changes.
