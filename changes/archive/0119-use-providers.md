---
module: cue
phase: applied
run: 20261228T010446-fd83d8a4f02597b233282f5e
set:
    depends_on:
        - audio
        - providers
---

## Motivation

The previous change added the `providers` module, which holds all the code that knows OpenRouter's and fal's APIs. `cue` still has its own copy. While both exist, a fix to one can miss the other.

Make `cue` call the module and delete its copy. After this, changing a provider's request or reply handling no longer needs a `cue` change unless a command's behavior changes too.

## Interface

No visible change. Every command keeps its output, error codes, messages, hints and network requests.

## Added

## Modified

## Removed

## Decisions

## Removed decisions

- wire-inputs: fal `audio_urls` embeds each permitted WAV as an `audio/wav` base64 data URI. The 15 MB limit measures 15,000,000 raw WAV bytes, including the container.

- provider-prices: OpenRouter's USD rates use Seed `pricing.completion` per output `second` and Drama `pricing.prompt` per input `character`. Accept fal Seed USD rates per `second` or `minute` and report the provider's billing unit.

- provider-prices: Multiple catalog entries for the same configured model or endpoint return an ambiguity diagnostic.

- pending-billing: Valid OpenRouter records whose cost is absent or null can be delayed metadata. A mismatched generation ID or malformed non-null amount is an invalid record and does not qualify for a timed retry.

- fal-queue: Poll uses the retained request ID as a single path segment at `/bytedance/seed-audio-1.5/requests/ID` on the queue origin. The status response identifies that request with `request_id`.

- fal-queue: Apply the existing 64 MiB speech response limit to fal media downloads, including responses without a declared length.

- fal-queue: Accept fal request IDs of 1–256 ASCII letters, digits, underscores, or hyphens. If the result includes a request ID or status, it must agree with the completed request.

## Notes

Needs the change that adds the `providers` module. The removed Decisions are now specs of that module.

These parts stay in `cue`: finding and checking keys in the environment, reservations, retained jobs, storing recordings, the ledger, retry rounds for `sync-cost --pending`, historical price assumptions, and every hint that names a command.

A scratch version replaced about 820 lines with 120, and all 1,613 `cue` eval cases passed. A few places need care:

- `project.encodeWireJob` still turns a compiled request into the module's request. It keeps the check that the adapter suits the model, and it maps a reference limit error to `ErrWireReferences` with the voice or job as the subject.
- `cue poll` records a result failure only when the module says the job had completed. `RecordFalResultFailure` then closes the job for HTTP 400 or 422 and keeps it queued for anything else. A failed download must leave the job queued.
- `sync-cost --pending --wait` passes its batch deadline to each lookup, so the module's five seconds can't extend it.
- The model IDs in `project/strategy.go` come from the module, so a strategy and a request can't disagree.

The billing adapter still requires a complete, bounded HTTP 404 body before it enables manual settlement. An offline regression confirmed that a truncated 404 clears eligibility from a previous lookup and leaves the hold in place. Another regression confirmed that HTTP 206 retains Cue's submission diagnostic and the observed status.

Cue now inherits the shared parser's treatment of provider responses. For example, repeated fields in unused JSON metadata can cause a response to be rejected. Catalog prices retain the provider's decimal representation, including values outside the old floating-point range.

Full Fireweed verification, the providers evals, `go vet ./...`, and the CGO-disabled executable build passed offline. Fireweed reported case-count warnings for existing evals.
## Provenance

- impl 2026-12-28T01:18:07.743701611Z agent=sh fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1619 failing=0 passing=1619

