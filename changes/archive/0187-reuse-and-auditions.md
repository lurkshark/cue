---
module: cue
phase: applied
run: 20270101T112506-b54aff1d7aaa72f11eb0d900
---

## Motivation

A recording that was paid for should be found again whenever the same request comes up, and never be bought twice. That can only be shown once an order can be sent, so this follows `cue submit`. Auditions follow the same path. A voice is chosen by hearing it speak a line, and that recording belongs to the voice and to no scene.

## Interface

- `production.plan`, `production.compile` and `production.order` use the actions `reuse` and `pending`.
- `scene.selected_takes`, `take.request` and `take.request.voice_refs`.
- `production.order(requests, replace_damaged=True)`.

- `production.audition(voice, line_or_text, direction=)` returns a request for one line without a reference.
- `production.test_line(voice, line, term=)` returns a request with the voice's current reference, for the whole line or a phrase around a term.
- `voice.auditions` lists what was ordered, with its text, state and take.

## Added

### CUE-600
A recording MUST match a request only if its receipt and its bytes both check out. Each job is reported as recorded, missing, out of date or damaged. An imported take is playable, and its match is unknown.

### CUE-601
Going back to an earlier text or direction MUST find the recording that was made from it. Changing a listening sample or an edit leaves every match alone. Changing a generation reference lists exactly the scenes in which that voice speaks.

### CUE-602
An audition MUST contain one spoken line with its direction and readings, and no reference, scene sound or other voice. It works for a voice without any scene. An empty line or one over 25 words fails, and fewer than 6 words gives a warning.

### CUE-603
A line test MUST use the voice's permitted reference. With `term`, it takes a phrase around that use, also from a line that is too long.

### CUE-604
`production.plan` MUST list terms that several voices speak, with the recordings that already contain them, and suggest a test only for voices without one. Tests are never part of the total.

### CUE-605
`voice.auditions` MUST list every audition of that voice, oldest first, with the exact text and direction sent, its state and its take. Later changes to the voice or the glossary don't alter the list.

### CUE-606
An audition MUST NOT change a scene, readiness or the program. Its hold and charge count in the budget.

### CUE-607
A job with a matching recording MUST be `reuse`, and one with an unsettled request `pending`. Neither adds to an estimate or is sent again, also when it comes from another scene and also when something would block a new request.

### CUE-608
`scene.selected_takes` MUST list the selected take of each job. `take.request` is the request a recording was made from, or `None` for an imported take. Its `voice_refs` maps each voice to the digest of the reference that was sent.

### CUE-609
A job whose paid recording is damaged or missing MUST be `blocked` and name the file to put back, and never be `record`. Only an order with `replace_damaged=True` buys it again, once, and `cue submit` lets that order through.

### CUE-610
While an issue's `regenerate` choice is open, a part that records that performance again MUST be sent only if the grant was given under that choice, the request differs from the earlier recording's, and no other retake for that choice is open or delivered. Under the delegated and consultative policies the choice MUST be the producer's. A choice that changed after the grant stops only that part.

## Modified

## Removed

## Decisions

- When several intact recordings match, prefer the selected take and then the earliest one.

- A pronunciation test has at most 25 spoken words, is always optional and leaves the script's canonical line unchanged.

- Suggest a pronunciation check for a term only when at least two voices speak it across active scenes.

- An audition for a role belongs to the voice. Never store it as a hidden scene, because scenes count toward the forecast, readiness and the program.

## Notes

- With `CGO_ENABLED=0` and both provider keys unset, `go test ./packages/cue/evals -run '^Test_CUE_60[0-9]_|^Test_CUE_610_' -count=1 -v` built against `3266aba` and failed on the missing behavior for every assigned ID. The baseline recorded, selected and played fixtures through the public commands. Its plan omitted receipt status and pronunciation evidence, compile treated intact, pending and damaged purchases as new work, Starlark lacked the audition, line test and take-request operations, and submit sent performance parts without the matching regeneration choice or despite an existing retake. The existing producer-only choice checks passed under delegated and consultative policy.
- The charge settlement case uses the existing `requireSubmitSettlement` guard because `sync-charges` supplies the later `cue attest charge` route. CUE-606 also has active coverage for the audition hold and unchanged scene, readiness and program. The changed-choice fixture moves from consultative to delegated policy so the separate rule ending grants on entry to consultative policy does not interfere.
- The public boundary needs no changes to `packages/cue/api.go`. The implementation can extend `internal/project/production_plan.go`, `request_reuse.go`, `recording_receipt.go`, `orders.go`, `order_grant.go`, `order_submission.go`, `regeneration.go`, `casting.go`, `line_test_quote.go`, `pronunciation_checks.go`, and `role_auditions.go`, with bindings under `internal/scripthost`. These are implementation-writable and need no eval-phase stub.
- The existing CUE-545 and CUE-567–599 eval subset passed on the same baseline with `go test ./packages/cue/evals -run '^Test_CUE_(545|56[7-9]|57[0-9]|58[0-9]|59[0-9])_' -count=1`. No earlier assertions needed edits. A separate baseline fixture check confirmed that the synthetic MP3 with a new ID3 tag is accepted, retained under a different digest and playable.
- The previous implementation attempt at `811a070` reported a 13,750-micro estimate for the first CUE-605 order and 12,500 micros for the CUE-606 hold order. The earlier Seed pricing uses 500 milliseconds per spoken word plus one second at 2,500 micros per second. CUE-586 requires refusing reserves below the estimate. Both fixtures now assert `INSUFFICIENT_RESERVE` for the previous 10,000-micro grant, then grant the positive estimate returned by the order.
- The CUE-609 fixture previously tried to reselect the already selected original and expected a saved change. CUE-592 preserves the existing selection when a new take is delivered. After restoring the original bytes, both damage cases now verify the original remained selected, select the replacement and then run the existing reselect and remaining assertions.
- The same offline fail-first command was rerun against `3266aba` after the fixture corrections. It built and failed on missing behavior for every ID from CUE-600 through CUE-610. The producer-choice case passed and the guarded settlement case skipped as before.

- The implementation saved at `811a070` was restored against the same implementation base. The audited CUE-605 and CUE-606 cases reject the previous reserve and pass with the estimate returned by the order. Both CUE-609 cases pass with the existing selection preserved during replacement, and they verify that the plan finds either intact take when selected after restoration. These cases ran directly against the audited evals.
- With CGO disabled, provider keys unset, and synthetic provider transports, `go test ./packages/cue/evals -run '^Test_CUE_(545|56[7-9]|57[0-9]|58[0-9]|59[0-9]|60[0-9]|610)_' -count=1 -v` passed 82 top-level cases. Every ID from CUE-591 through CUE-610 had an active passing case. Seven cases skipped at existing gates for settlement, recovery or fal queue behavior. The same offline setup passed all seven cases for CUE-018, CUE-383, CUE-399, CUE-402 and CUE-555.
- The controller reported one regression, CUE-401, which was reproduced offline. Default request summaries now omit the request digest. A separate opaque ID identifies sample requests, and scripts can still explicitly select `digest` and `prompt`. An offline CLI check confirmed that two distinct auditions have distinct refs and that an audition returns its prompt and digest on explicit selection while omitting both by default.
- The offline retry passed 96 top-level cases with seven existing skips in `go test ./packages/cue/evals -run '^Test_CUE_(018|383|399|401|402|405|545|555|56[7-9]|57[0-9]|58[0-9]|59[0-9]|60[0-9]|610)_' -count=1 -json`. All five CUE-401 cases passed, and every ID from CUE-600 through CUE-610 had an active passing case.

## Provenance

- evals 2027-01-01T11:31:42.936818083Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=950 failing=27 passing=915
- audit 2027-01-01T11:32:11.783779739Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T11:46:23.036424537Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=952 failing=0 passing=944

## Audit

No findings; checked CUE-600, CUE-601, CUE-602, CUE-603, CUE-604, CUE-605, CUE-606, CUE-607, CUE-608, CUE-609, CUE-610
