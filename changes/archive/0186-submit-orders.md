---
module: cue
phase: applied
run: 20270101T104225-56da714fae8bb807d8604368
---

## Motivation

This is where money is spent. An order has to survive a lost connection, a closed laptop and a second agent, and never buy the same recording twice.

## Interface

`cue submit ORDER` sends the parts that are still needed, up to four at a time, writes progress to stderr and returns each part with its state, take, charge and next step. States are `recorded`, `pending`, `uncertain`, `failed` and `reused`. OpenRouter needs `OPENROUTER_API_KEY`.

## Added

### CUE-591
Each part MUST be sent at most once, with exactly the frozen model input and only the permitted references. The request and its hold are stored before anything is sent. No key ever appears in output or in the project.

### CUE-592
A part MUST become `recorded` only when its complete audio is stored, decodes and isn't silent. It is judged by its bytes, whatever its content type says. The first recording of a scene's job is selected only if its request still matches the project. Otherwise it is kept as a take. An existing selection stays.

### CUE-593
Holds MUST be taken one at a time. If only one of two competing parts fits the budget, one is sent and the other is refused, also across processes.

### CUE-594
Running `cue submit` again MUST continue the order. It skips recorded parts and sends those for which no hold was ever stored. Storing the hold counts as sending. A part whose process stopped before an answer was stored becomes `uncertain` when the provider's time limit has passed, and MUST NOT be sent again. Until then it is `pending`. Two processes submitting one order send each part once.

### CUE-595
After a timeout, a lost connection or an unusable response, the part MUST be `uncertain`, keep its hold and never be sent again by this order. A charge of zero is never assumed.

### CUE-596
When a provider rejects a part, its state MUST be `failed` with the HTTP status and the provider's reason if it gave one, kept across restarts. The hold stays until the charge is settled. The other parts continue.

### CUE-597
An order with parts that failed or are still missing MUST make `cue submit` exit nonzero and list them, with every recording that arrived kept and usable.

### CUE-598
Before sending each part, `cue submit` MUST check the grant, the expiry of the grant and the order, the budget, the permission for each reference, the provider's key, and that the part still matches the project. If a check fails, the part isn't sent and takes no hold, and the result names it and the reason. Parts already sent are still collected.

### CUE-599
Just before sending a part, `cue submit` MUST look for the same request in every order of the project. If a verified recording exists, the part is `reused`. If another part with that request is pending, has an unsettled charge or waits for recovery, or its paid recording is damaged, the part isn't sent, takes no hold and names the other one. This check and storing the hold MUST be one transaction.

## Modified

## Removed

## Decisions

- A grant pays for each request once. A failed or uncertain part keeps its hold until it is settled and is never sent again under the same order.

- Repeating a submission after its deadline can return the retained jobs, including failed ones, but never starts a new purchase.

- An HTTP 4xx or 5xx response records a failed attempt and leaves its hold in place until the charge is reconciled.

- A queued part, or one with evidence of a delivered recording, still blocks buying the same request again after its charge is settled. The exception is a fal part that was reported complete without a usable result.

- Report a provider's failure reason as the provider's own text and never as advice from Cue.

- After committing a part's hold, `cue submit` writes progress to stderr before entering the provider transport for that part.

## Notes

Requests go through the `providers` module. Evals use the injected transport and synthetic audio only.

The targeted CGO-disabled Cue run built on the pre-submit baseline with provider keys unset. At least one active case for every ID from CUE-591 through CUE-599 reached and failed at the missing `submit` route. CUE-018 and CUE-383 passed with the independent command probe. The evals use injected HTTP transports, synthetic media, persisted project reads and independent processes. The process cases cover competing holds, a stopped sender before and after the provider deadline, and duplicate requests in the same order and in different orders.

A temporary test overlay bypassed only the existing `submit` availability guard to exercise prerequisite setup on the baseline. CUE-555 reached the injected submit in its check, render and listen cases. CUE-572 and CUE-573 reached submit after preparing their reference and export. All seven submit-gated cases from orders-and-grants reached their submit calls. The refusal-only CUE-585 and policy-switch CUE-590 cases passed in that probe because an unknown verb already refuses; the active CUE-598 cases additionally require per-part refusal reasons and unchanged holds. The original tests and guards remain.

The open-hold check and render case from check-and-render runs when `submit` is available. The active CUE-599 cases cover in-flight requests, unsettled failures and uncertainty, verified reuse and damaged audio. The recovery case uses the `sync` help gate until recover-recordings supplies the recoverable state. Billing settlement and damage after settlement wait for `attest charge` in sync-charges. The settled fal queue and completed-without-result exception wait for fal-orders to advertise `submit --wait`.

The existing public `RunWith` facade accepts all eval inputs. The command dispatch and help under `packages/cue/internal/command`, and order, spend, and recording state under `packages/cue/internal/project`, remain writable for implementation.

The CUE-594 audit correction stops a child inside a stderr progress write once a separate `cue budget` process sees the hold. Entering the injected transport fails the test. Later submissions must preserve the hold without a charge or take and report `pending` before the provider deadline and `uncertain` thereafter. The original interruption after transport, continuation, and concurrent submission cases remain. The targeted run with CGO disabled and provider keys unset failed at the baseline's missing `submit` command after building the project, order, grant, and budget.

The saved challenge evidence in `93592fe` identified two fixtures whose expectations treated the grant reserve as the part hold. CUE-589 sets each priced part's hold at its suggested reserve when the grant is sufficient, and its submission eval checks that sending takes the allocated hold. The corrected CUE-591 fixture grants 12,000 micros and checks the exact 11,250-micro allocation before sending. At transport entry, a separate budget process must see 11,250 held and 8,750 available. The corrected CUE-545 fixture grants 2,000 micros and checks the exact 460-micro allocation before sending. It checks for 460 held and 9,540 available before and after check and render. Both fixtures retain their original reserves and recording assertions.

A fresh targeted run on the pre-submit baseline built with CGO disabled and provider keys unset. The CUE-591 fixture verified its allocation before reaching the expected unknown `submit` command, and the CUE-545 fixture skipped at its existing submit availability gate.

The restored implementation passed both independently corrected fixtures. CUE-591 observed the durable 11,250-micro hold before transport, and CUE-545 verified that check and render agree while the allocated 460-micro hold stays open. The corrected CUE-594 process case also passed when the sender stopped during the progress write before transport.

The targeted Cue eval run passed all 53 active top-level cases across CUE-018, CUE-383, CUE-545, CUE-555, CUE-572, CUE-573, and CUE-582 through CUE-599. It ran with CGO disabled, provider keys unset, and injected transports and synthetic audio. Six cases skipped at their existing gates for recovery, charge settlement, or fal queue behavior.

## Provenance

- evals 2027-01-01T10:47:19.718041976Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=915 failing=37 passing=860
- audit 2027-01-01T10:47:50.803474935Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T10:52:25.909708347Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=919 failing=0 passing=912

## Audit

No findings; checked CUE-591, CUE-592, CUE-593, CUE-594, CUE-595, CUE-596, CUE-597, CUE-598, CUE-599
