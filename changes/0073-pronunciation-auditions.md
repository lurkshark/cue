---
module: cue
phase: impl
run: 20261223T052012-d93e6d9088bd6419a11067ac
---

## Motivation

The Averoigne director missed two vowel disagreements. Make relevant comparisons discoverable without requiring extra purchases.

## Interface

cue test-line SCENE CUE [--term TERM], cue estimate SCENE, cue terms --find TERM, cue compare --term TERM.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### CUE-181
Cue MUST quote one short spoken line using the selected voice and exact approved reference. With --term extract a bounded contiguous phrase containing the requested occurrence even from an overlong line. Reject missing or ambiguous occurrences with actionable alternatives. Preserve canonical text and show the exact spoken variant and optional cost.

### CUE-182
During estimate and review, Cue MUST surface recurring readings across voices with existing audition, test or matched take evidence prioritized before any optional purchase. Link actual comparison commands and identify uncovered speakers. Avoid duplicate test suggestions. Never include optional tests in the main estimate.

### CUE-183
Allow a scoped pronunciation note for a speaker and term with reason and evidence. Show intentional variants separately from unreviewed differences. Superseding an exception MUST preserve the older note and identify affected cues without marking unrelated lines defective.

## Modified

## Removed

## Decisions

- A line test uses the recording quote fields and Seed duration basis with at most 25 spoken words, plus `canonical_text` for the unchanged cue, `excerpt` for a term selection in canonical spelling, `spoken_text` for the glossary-applied selection, and `optional: true`. `cue show QUOTE` exposes the frozen compile-format request for an offline receipt, and `cue import audition` accepts that receipt as pronunciation test evidence.
- Term selection uses the existing exact whole-phrase rules. A missing occurrence returns `TEST_TERM_NOT_FOUND` and points to `terms --find`, while `AMBIGUOUS_TEST_TERM` points to a uniquely identifying phrase with more context. Both identify the cue.
- Estimate and recording review expose `pronunciation_checks` grouped by term. The `evidence` entries identify bare `voice`, retained `take`, `kind` (`audition`, `test`, or `matched_take`), and runnable `compare_args`. Each check lists `uncovered_voices` and at most one optional suggestion per uncovered speaker in `suggested_tests`, with `voice` and `test_args`.
- Record a scoped exception with `cue terms --note TERM --voice ID --reading TEXT --reason TEXT --evidence take:ID [--supersedes NOTE]`. The response returns the saved `note` with its ID and the scoped `affected_cues` in scene and cue order. A successor references a current note for the same voice and term.
- Lookup and term comparison return current `intentional_variants` alongside `unreviewed` cue identities. Lookup also returns `prior_variants` with the original reasons and evidence.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_18[123]_' -count=1` built and reproduced the expected baseline failures. CUE-181 received `USAGE` for whole-line and contextual `test-line` requests. CUE-182 priced the main performance at 50,000 micros with a 75,000-micro reserve and opened the matched take's review page. Both responses omitted the cross-voice check. CUE-183 established three playable canonical occurrences before `terms --note` returned `USAGE`.
- The evals use synthetic PCM16 WAVs, exact frozen request receipts, a fixed clock, and an injected transport that rejects HTTP traffic.
- CUE-181 can extend the writable command dispatch in `internal/entry/run.go` and `recording_quotes.go`, and reuse the request, quote, and receipt paths in `internal/project/casting.go`, `compile_scene.go`, `recording_quote_store.go`, and `audition_recording.go`. CUE-182 can use the writable estimate and review commands, `internal/project/term_comparison.go`, and `request_reuse.go`. CUE-183 can extend `internal/entry/terms.go` and `compare_term.go` and reuse the matching and catalog paths in `internal/project/glossary.go`, `term_comparison.go`, and `catalog.go`. The retained public boundary is sufficient for all three IDs.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify pronunciation-auditions` passed the evals phase. The module report recorded 1,142 passing cases, 5 skips, and 10 expected fail-first cases across CUE-181 through CUE-183. Fireweed reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
## Audit

No findings; checked CUE-181, CUE-182, CUE-183
## Provenance

- evals 2026-12-23T05:31:15.910979Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1157 failing=10 passing=1142
- audit 2026-12-23T05:31:39.364746Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0

