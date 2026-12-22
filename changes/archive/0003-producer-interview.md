---
module: cue
phase: applied
run: 20261222T081944-b80d74ceec897009ea568c95
---

## Motivation

A director should resume a partially answered interview without repeating settled choices.

## Interface

cue answer KEY VALUE ... [--reason TEXT]; cue setup --preview; cue setup; cue show brief. Use title, audience, treatment, narrator, sound, strategy, editorial_policy. Use integrated-scene@1 and layered-scene@1 as initial strategy values. Offer delegated by default without requiring an explicit answer.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### CUE-007
answer MUST commit any valid subset atomically and return known fields and remaining questions. Reject unknown fields, duplicates and blank answers together. next MUST ask for the earliest missing required field, respect revisions of answers and offer integrated and layered strategy tradeoffs after creative intent.

### CUE-008
A missing editorial_policy MUST resolve to delegated. Offer consultative and autonomous explicitly. Changing mode, including after setup, requires a recorded producer choice and rationale via --reason TEXT. Reject invalid modes or missing rationale and show prior policy and current authority on reopen. A policy change preserves authored work.

### CUE-009
Preview MUST expose a readable Markdown bible and missing answers without persisting it. With all fields except optional policy answered, setup MUST freeze the preview as a versioned brief and create exactly one addressable opening draft 01 tied to the first source. Refuse incomplete setup, preserve authored content on repeat, and direct next to adaptation.

## Modified

## Removed

## Decisions

- Ask required questions in the order listed in Interface. `answer` returns an `answers` object keyed by field, and `answer` and `setup --preview` expose unresolved required questions in `remaining` as objects with `field` and `question`.
- `next` reports the effective mode in `policy` and its practical scope in `authority`. After a change it also reports the immediately preceding mode in `prior_policy` and the producer's rationale in `reason`.
- `setup --preview` and `show brief` return Markdown in `text`. `show brief` exposes the frozen brief's version in `brief_revision`, and the opening draft is discoverable in `status.scenes` by `ref` and readable with `show scene:01`, which exposes its `ref`, `source`, and `draft` status.
- Answers may be recorded before the first source import. Repeating the same answers reuses the current content revision.
- Subsequent creative answers appear in previews. The original frozen Markdown remains available through `show brief` and `next` reports the live policy.

## Notes

- The CGO-disabled module evals ran offline with a writable Go build cache and `GOPROXY=off`. CUE-007 failed when a valid partial answer returned `USAGE`. CUE-008 failed when an explicit mode with a producer rationale returned `USAGE`. CUE-009 failed when a preview of an unanswered interview returned `USAGE`. Existing CUE-001 through CUE-006 evals passed.
- `fireweed verify producer-interview` accepted the fail-first results and reported the existing CUE-005 case-count warning.
- `packages/cue/internal/entry/run.go` is writable for command dispatch, guidance, and JSON results. `packages/cue/internal/project/source.go` and new files under `packages/cue/internal/project/` are writable for answer and policy state, content revisions, the frozen brief, and the opening draft. The retained command boundary already supports the evals.
- Offline implementation verification passed with `CGO_ENABLED=0`, `GOPROXY=off`, and a writable Go build cache. Fireweed reported the existing CUE-005 case-count warning.
- An offline CLI smoke check reopened a legacy source catalog, retained two concurrent answer batches, and confirmed concurrent setup calls shared one brief revision and opening draft. It also checked identical answer retries and preservation of the frozen brief after interview edits.
## Audit

No findings; checked CUE-007, CUE-008, CUE-009
## Provenance

- evals 2026-12-22T08:24:46.924136Z agent=codex fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=44 failing=5 passing=39
- audit 2026-12-22T08:25:12.31864Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T08:31:49.066796Z agent=codex fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=48 failing=0 passing=48

