---
module: cue
phase: applied
run: 20261230T233150-e71fbc11dfa828801c342d5c
---

## Motivation

A director wanted to cast a five-role drama before writing its scenes. `cue cast` only reads a line from a scene, so five audition lines went into two temporary drafts that were later replaced by the real scenes. That left casting material in the screenplay's history and made it hard to resume a half-cast project. A director should be able to audition a role from its voice card alone.

## Interface

- `cast --voice ID --line TEXT [--direction TEXT]` quotes an audition for a role. Without `--direction` it uses the voice card's direction.
- `cast --voice ID` lists the auditions ordered for that role.
- The quote and each listed audition have `voice`, `line`, `spoken_line` and `direction`. Neither has a `scene`.

`cast SCENE CUE DIRECTION` and `production.audition` stay as they are.

## Added

### CUE-329
With a voice card and a strategy, `cast --voice ID --line TEXT` MUST return a quote in a project that has no scenes. The word limit, duration warnings, glossary readings, price, routing and expiry are those of a scene audition. The model receives the same request as for a scene cue with the same words and direction. `line` is the text as given and `spoken_line` is the text after glossary readings.

### CUE-330
A role audition MUST be ordered, recovered, imported and settled with the commands and authorization that a scene audition uses. A matching pending or delivered audition is reused under the same rules, without another request or hold. The result is a playable take.

### CUE-331
An explicit `--direction` MUST govern the audition whatever the voice card says, then or later. Without it, a quote goes stale when the card's direction changes, and names the command that quotes it again. A blank direction or line fails with `INVALID_AUDITION_LINE`, and an unknown voice with `VOICE_NOT_FOUND`.

### CUE-332
`cast --voice ID` MUST list every audition ordered or imported for that role from a `--voice` quote, oldest first, with its job, state, exact line, direction and next action. Pending, failed and playable auditions can be told apart, and playable ones name their take. The list is the same after a restart, and later changes to the voice card, glossary or scenes don't alter the recorded text.

### CUE-333
Role auditions MUST NOT add or change a scene, cue or scene history, and don't count toward readiness, the script forecast, the program or a delivery. Their holds and charges count in the budget and are listed by `jobs`.

### CUE-334
A playable role audition MUST work with `cast-reference` and `reference` under the existing rules for scene auditions. Quoting, ordering, listing or listening to one never grants permission to use it for generation.

### CUE-335
A saved copy of a project MUST keep its role auditions, with their audio, receipts and charges, as it keeps scene auditions.

## Modified

## Removed

## Decisions

- cast-for-role: An audition for a role belongs to the voice card. It isn't stored as a hidden scene, because scenes feed the forecast, readiness and the program.
- cast-for-role: There is no new comparison command. Attach the candidates with `reference take:ID --voice ID --purpose listening`, then run `compare ID --level-match`.
- cast-for-role: The list leaves out quotes that were never ordered. They expire after an hour and hold no audio.

## Notes

From issue #54. Its `cast quote`, `cast list` and `cast compare` subcommands are left out, because `cast` already takes a scene as its first argument.

`CompileAudition` in `project/casting.go` reads the line from a scene cue, and `AuditionSource` records which one. A quote's `scene_id` is required in `recording_quotes`, and a take's in `recording_takes`. `provider_submission.go`, `provider_delivery.go` and `kept_delivery.go` look the scene up when they submit, store or recover an order, so an audition without a scene must be handled in each of them. `save_copy.go` and the other `save_*.go` files decide what a saved copy keeps.

For the evals, use the case from the issue. Cast five roles with two auditions for one of them and one failed order, restart, and check that `estimate --script`, the scene list and the program are what they were before casting.

The public command evals are in `packages/cue/evals/cast_for_role_test.go`. The fail-first command was `env -u FAL_KEY -u OPENROUTER_API_KEY CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(329|33[0-5])_' -count=1`. All seven IDs failed on the baseline with `USAGE` at the new `cast --voice` form. The retained scene controls for OpenRouter and fal accepted the same pre-setup glossary and later scene fixture. The OpenRouter control also completed pending reuse, recovery, playback, receipt lookup and exact settlement through the injected transport. The existing CUE-179, CUE-180, CUE-194 and CUE-213 cases passed in the same offline environment alongside the expected role failures.

CUE-329 and CUE-331 exercise compilation, strategy routing and quote inspection in `internal/project/casting.go`, `recording_quotes.go` and `recording_quote_store.go`. CLI arguments, list and quote results can be added in `internal/entry/run.go` and `recording_quotes.go`. CUE-330 and CUE-332 cover order, recovery, imported auditions, chronology and frozen text. The writable paths include `internal/project/provider_submission.go`, `provider_delivery.go`, `kept_delivery.go`, `audition_recording.go` and `spend_budget.go`. The recovery fixture temporarily refuses the receipt write after the public command reserves the job. It does not seed job, quote or audio rows.

CUE-333 checks the scene list and readiness, cue document, scene history, forecast, program and independently reproduced delivery against a published control. CUE-334 exercises independent reference permission through `internal/entry/reference.go` and `internal/project/audition_reference.go`. CUE-335 checks both paid and imported evidence in a reopened copy, including original audio export, public receipt history and settled charges. The copy paths include `internal/project/save_copy.go`, `save_catalog.go` and `save_evidence.go`.
## Audit

No findings; checked CUE-329, CUE-330, CUE-331, CUE-332, CUE-333, CUE-334, CUE-335
## Provenance

- evals 2026-12-30T23:44:12.607094506Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1742 failing=9 passing=1733
- audit 2026-12-30T23:44:41.522421306Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-30T23:56:37.580243458Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1742 failing=0 passing=1742

