---
module: cue
phase: applied
run: 20261223T032745-f2fcb78a4962b13530cc9e6f
---

## Motivation

The layered workflow needs continuous dialogue plus individually reusable effects and beds.

## Interface

Use plan, prompts, compile and production.compile with layered strategy. Supply a provider voice ID per speaker.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### CUE-167
Cue MUST generate one fish-audio/drama-3 performance of ordered voice and directed text pairs, bracketed acting direction and pronunciation-aware readings. Preserve canonical punctuation and words when stripping allowed acting tags. Reject changed speech, invalid nested tags, ambiguous beat syntax and missing fish_id. Reject acting markup inside a multiword pronunciation and retain valid tags adjacent to the phrase. Surface the affected turn in glossary previews.

### CUE-168
Generate one Seed job per sfx or ambience cue keyed by cue ID with decimal seconds and description via its own route. Omit pauses and score from purchases. A changed sound template, duration or route MUST invalidate exactly the affected jobs. Editing speech MUST leave unchanged sound jobs reusable.

## Modified

## Removed

## Decisions

- The Drama performance exposes ordered `turns` in prompts and the compile export. Each turn has `voice` holding the card's `fish_id` and `text` holding the full directed model input. Seed sound jobs use the existing `prompt` field.
- Invalid Drama direction or ambiguous foreground beat order returns `INVALID_DRAMA_DIRECTION` with the affected cue ID. An unbound speaking voice returns `FISH_ID_REQUIRED` with the voice ID.

- Layered compilation returns the performance first, followed by sound jobs in cue order for cue kinds with a configured route.
- A Drama template receives bracketed card direction and bracketed whole-turn delivery. For inline delivery, the reading carries the acting tags and the delivery field is empty.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(167|168)_' -count=1 -v` built and reached public assertions for both IDs. For CUE-167, valid layered compilation and each invalid-turn request returned `COMPILE_STRATEGY_UNSUPPORTED`. Glossary preview treated the split phrase as eligible, omitted the blocked turn, and accepted the blocked batch. For CUE-168, layered prompts, export, and plan returned `COMPILE_STRATEGY_UNSUPPORTED` before producing sound jobs or fingerprints.
- The evals create the project, cast, strategy versions, scenes, and glossary through public commands. Compilation uses the existing offline transport, which fails the test if called.
- Implementation can extend the shared compiler in `packages/cue/internal/project/seed_direction.go`, with Drama and Seed sound compilation in new disposable files beside it. Glossary previews can share the directed-turn projection through `glossary.go` and `glossary_match.go`. The existing command and hosted entry points in `packages/cue/internal/entry/compile.go`, `packages/cue/internal/entry/run.go`, `packages/cue/internal/entry/help.go`, and `packages/cue/internal/hosted/production.go` can expose the results and diagnostics. The public Go boundary already supports these calls.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify drama-and-sound` passed the evals phase. Fireweed reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- Each intentional strategy selection now includes the starting revision in its apply key. Restoring an earlier pin no longer requests the original historical receipt. The receipt and digest checks are unchanged.
- An offline CLI and hosted smoke test used fresh keys and verified fingerprint isolation for effect templates, ambience routes, duration edits, and speech edits, along with historical receipt replay. Its injected transport fails on any provider call.

## Audit

No findings; checked CUE-167, CUE-168
## Provenance

- evals 2026-12-23T03:30:04.953614Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1085 failing=11 passing=1072
- audit 2026-12-23T03:30:33.41915Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T03:32:00.223792Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1089 failing=0 passing=1087

