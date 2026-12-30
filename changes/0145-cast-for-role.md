---
module: cue
---

## Motivation

A director wanted to cast a five-role drama before writing its scenes. `cue cast` only reads a line from a scene, so five audition lines went into two temporary drafts that were later replaced by the real scenes. That left casting material in the screenplay's history and made it hard to resume a half-cast project. A director should be able to audition a role from its voice card alone.

## Interface

- `cast --voice ID --line TEXT [--direction TEXT]` quotes an audition for a role. Without `--direction` it uses the voice card's direction.
- `cast --voice ID` lists the auditions ordered for that role.
- The quote and each listed audition have `voice`, `line`, `spoken_line` and `direction`. Neither has a `scene`.

`cast SCENE CUE DIRECTION` and `production.audition` stay as they are.

## Added

### new:cast-without-scene
With a voice card and a strategy, `cast --voice ID --line TEXT` MUST return a quote in a project that has no scenes. The word limit, duration warnings, glossary readings, price, routing and expiry are those of a scene audition. The model receives the same request as for a scene cue with the same words and direction. `line` is the text as given and `spoken_line` is the text after glossary readings.

### new:cast-role-order
A role audition MUST be ordered, recovered, imported and settled with the commands and authorization that a scene audition uses. A matching pending or delivered audition is reused under the same rules, without another request or hold. The result is a playable take.

### new:cast-role-direction
An explicit `--direction` MUST govern the audition whatever the voice card says, then or later. Without it, a quote goes stale when the card's direction changes, and names the command that quotes it again. A blank direction or line fails with `INVALID_AUDITION_LINE`, and an unknown voice with `VOICE_NOT_FOUND`.

### new:cast-role-list
`cast --voice ID` MUST list every audition ordered or imported for that role from a `--voice` quote, oldest first, with its job, state, exact line, direction and next action. Pending, failed and playable auditions can be told apart, and playable ones name their take. The list is the same after a restart, and later changes to the voice card, glossary or scenes don't alter the recorded text.

### new:cast-role-outside-script
Role auditions MUST NOT add or change a scene, cue or scene history, and don't count toward readiness, the script forecast, the program or a delivery. Their holds and charges count in the budget and are listed by `jobs`.

### new:cast-role-reference
A playable role audition MUST work with `cast-reference` and `reference` under the existing rules for scene auditions. Quoting, ordering, listing or listening to one never grants permission to use it for generation.

### new:cast-role-saved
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
