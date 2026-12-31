---
module: cue
---

## Motivation

A scene took a quote, a grant and a submit for each job. One order can hold every recording for the production, with one grant that states how much may be spent.

## Interface

- `production.order(requests, label=)` returns an order, `order_19`, with its parts, reuse, estimate, suggested reserve and expiry. `project.orders`, `project.order(id)`.
- `cue budget [MICROS]` shows or sets the project's limit.
- `cue grant ORDER --reserve MICROS --reason TEXT [--expires TIME]`.

## Added

### new:was-cue-177
An order MUST freeze its requests with the model, the provider, the exact text and the references of each. Every part has an ID, `part:p_28`. Repeated requests are one part.

### new:was-cue-178
An order MUST be submitted only while each part matches the committed project. A script that has staged edits which change a part returns an estimate without an ID, and says to apply the change first. An order expires after seven days.

### new:was-cue-188
`cue budget` MUST show the limit, confirmed charges, holds, what is available and any overrun, in whole micros. The limit starts at zero. Setting it to zero stops new purchases and keeps every hold and charge.

### new:was-cue-189
A grant MUST cover one order with its exact parts and references, up to the reserve, until it expires. It never sends anything, and scripts can't create one.

### new:was-cue-190
A grant MUST be refused when the reserve is below the estimate, more than is available, or the order has expired or no longer matches. The error says which. A part with an unknown price needs `--accept-unknown`.

### new:withdrawn-reference
Withdrawing permission for a reference MUST stop every order that contains it, also after a grant and also if the same recording is permitted again. Other orders stay valid.

### new:orders-in-scripts
`production.order` MUST work only in `cue run`, and `cue eval` refuses it. A run that fails leaves no order. Preparing an order takes no hold and changes nothing in the production.

## Modified

## Removed

## Decisions

- A job can't be ordered if its estimate or suggested reservation doesn't fit the integer micros range.

- An order's total counts only new work. Reused recordings and duplicates may show their price but add nothing.

- Requests with the same digest are bought once.

- The expiry of an order stops new submissions only. Its frozen requests can still be inspected.

- Available funds are the limit minus confirmed charges and outstanding holds, and never below zero. An overrun is the part of a job's confirmed charge that exceeds its hold.

- A grant freezes the exact requests, provider, attachments and the permission revision of each attachment. It is no longer valid from the moment of its deadline.

- Buying a request that has no usable price requires explicit acknowledgment and a positive reservation.

- Block new orders while a provider cost is unsettled and has no hold.

- A grant for a retake is tied to the choice to regenerate that was active when the grant was recorded.

- Warn about an outdated supplier but don't block the order. Cue can't check offline whether the provider would accept it.

## Notes

Preparing an order stores it at once, outside any change, because it commits nothing about the production. A change that hasn't been applied expires after seven days, and so does an order. The old limit of one hour was too short to authorize and record a long production.
