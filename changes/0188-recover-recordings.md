---
module: cue
phase: impl
run: 20270101T114632-827d4e87eb5ef42bb4296a7c
---

## Motivation

A recording that was paid for must never be lost because the project couldn't store it at that moment. Recovery needed its own command and the right moment to run it. Now `cue sync` and `cue submit` do it without being asked.

## Interface

`cue sync` first recovers recordings that arrived and weren't recorded, without contacting anyone. `cue submit ORDER` does the same for its own parts.

## Added

### CUE-611
If a complete recording arrives and the catalog can't be written, its exact bytes and IDs MUST be kept with the part across restarts. `cue submit` fails and names the part. The next `cue sync` records it without a request or another hold.

### CUE-612
A kept recording whose bytes or IDs differ from what arrived MUST be refused and reported, with the hold unchanged. It can't be played or selected before it is recovered.

### CUE-613
If the work stopped between storing the audio and recording it, `cue sync` MUST check the request, the bytes and the IDs and then record the part. Repeating it changes nothing.

### CUE-614
A complete recording without a generation ID MUST be recovered as playable, with its charge unsettled. An ID is never invented.

## Modified

## Removed

## Decisions

A recorded order part's summary exposes the provider's exact `generation_id` when one was supplied. A response with no generation ID has no value for that field.

## Notes

The targeted Cue eval run built with CGO disabled and provider keys unset. CUE-611 through CUE-614 reached the missing `sync` command and failed. CUE-018 and CUE-383 passed with the independent route probe. The charge-dependent cases for CUE-393, CUE-584 and CUE-589 stayed gated on `attest charge`.

A temporary baseline fixture check exercised recovery through the existing `submit` route. It confirmed the catalog faults, the killed-child checkpoint, the original bytes, playback, replay and the 1,000- and 3,000-micro hold totals. The due CUE-599 recovery case passed with its existing lock fixture when exercised with its availability gate bypassed in that check. The lock case took about 41 seconds.

The recovery evals use injected HTTP transports, synthetic audio and independent Cue processes. The implementation can use the existing delivery and order code under `packages/cue/internal/project` and command routing under `packages/cue/internal/command`.
## Provenance

- evals 2027-01-01T11:58:36.473847851Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=963 failing=11 passing=944
- audit 2027-01-01T11:59:15.146003262Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0

## Audit

No findings; checked CUE-611, CUE-612, CUE-613, CUE-614
