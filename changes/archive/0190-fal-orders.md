---
module: cue
phase: applied
run: 20270101T124059-ec23f31d6d3924942813f1ab
---

## Motivation

fal queues a request and delivers later. An order has to be able to hold parts from both providers and treat them alike.

## Interface

`cue submit` queues parts for strategies that use fal and leaves them `pending`. `cue sync` collects them. `cue submit ORDER --wait SECONDS` does both. fal needs `FAL_KEY`.

## Added

### CUE-628
A part for fal MUST be queued once under the same grant, budget and reference checks. Its request ID is stored, and nothing is ever queued a second time for it.

### CUE-629
`cue sync` MUST leave a queued or running part `pending`, and fetch the result only when fal reports that it is complete. An unknown state or another request's ID is reported and changes nothing.

### CUE-630
A result MUST be downloaded only over HTTPS from `fal.media` or one of its subdomains, without a redirect and without sending the key. Its size is limited, and it is checked like any other recording. Its charge stays open until it is reported.

### CUE-631
If fal refuses the finished request with HTTP 400 or 422, the part MUST be `failed` with that status. Any other error leaves it `pending`, so that a later sync can collect it.

### CUE-632
`cue sync` MUST keep collecting a fal part after its charge is settled, until its recording arrives or fal refuses it. A recording that arrives then is kept as a take and never replaces a selection. If fal reported the part complete but gave no usable result, and its charge is settled, a new order with a new grant MUST be able to send the request again.

### CUE-633
If a provider accepted a queued request and the catalog couldn't store its ID, the ID MUST be kept and recovered in the same way, so the request is never sent again.

## Modified

## Removed

## Decisions

- The fal statuses `IN_QUEUE` and `IN_PROGRESS` both mean that a job is still queued.
- `cue submit --wait` starts its collection window after the order's submission attempts finish. A wait of zero seconds makes one collection pass.
- A fal recording collected after its charge was settled stays unselected even when the job has no current selection.

## Notes

The cue evals use public commands through injected offline transports for queue, polling, result, media and pricing traffic. They cover the frozen request and permission, durable holds, mixed-provider waiting, queue states and mismatched IDs, media checks, refusals and retries, collecting after settlement, and recovering an accepted ID after a catalog write failure. The earlier CUE-599 gate still skips before `submit --wait` is available. Its transport now uses the full model endpoint for the POST and the queue request path for status and result reads. The existing CUE-620 and CUE-621 pricing cases pass on the baseline.

The public reference setter rejects clips outside 2–30 seconds before an order can reserve money and prepares a stereo PCM16 WAV smaller than fal's byte limit. The cue eval also queues a reference at the two-second boundary. The providers evals PRV-003, PRV-009 and PRV-010 pass on the baseline and exercise wire limits and endpoints directly.

With CGO disabled and both provider keys unset, the targeted cue run failed on the baseline for CUE-628 through CUE-633. The fixtures reached submission with the expected historical estimates and grant reserves. The baseline refuses the fal route and rejects `submit --wait`, so it never attempts the expected queue exchanges. The retained implementation paths for these behaviors are under `internal/command` and `internal/project`.

Implementation uses the providers client for the fal POST, queue status, result and media requests. Cue saves the queue acknowledgment before updating the catalog and recovers it before polling. It also saves verified downloaded audio before committing the take. The existing order transaction validates and encodes the permitted clips before reserving the hold.

The initial focused run passed `Test_CUE_(599|62[89]|63[0-3])_` with CGO disabled, both provider keys unset, and all provider requests intercepted through injected offline transports. The final implementation passed the fal duplicate gate, mixed wait, matching completion, settlement, reorder and durable acknowledgment cases again. An offline SQLite fault test injected through a temporary Go overlay also passed. After a catalog trigger refused a downloaded result, the next sync recovered the exact audio without another fal request.

The broader offline regression run passed the selected cue help, order, settlement and recovery cases (`CUE-018`, `CUE-399`, `CUE-402`, `CUE-408`, `CUE-583`–`CUE-599` and `CUE-611`–`CUE-633`, where present in the filter). Final-code spot checks also passed `CUE-018`, `CUE-591`, `CUE-615`, `CUE-616`, `CUE-620` and `CUE-621`. The providers evals for reference limits, authentication, fal queue and result handling, and media download passed (`PRV-003`, `PRV-006` and `PRV-009`–`PRV-012`).
## Provenance

- evals 2027-01-01T12:55:39.468948533Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1008 failing=15 passing=992
- audit 2027-01-01T12:56:05.915292077Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T13:12:54.653096182Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1015 failing=0 passing=1015

## Audit

No findings; checked CUE-628, CUE-629, CUE-630, CUE-631, CUE-632, CUE-633
