---
module: cue
phase: applied
run: 20261223T045626-a6214bf8ccd484685173e188
---

## Motivation

A 1.46 second audition in The Double Shadow was too short to make a reference.

## Interface

cue cast SCENE CUE DIRECTION, cue cast-reference JOB --voice ID --permit-generation, cue reference, production.audition(voice, line) or production.audition(None, line, direction=...), project.take(id) and voice.set_reference(take, purpose=...). Use a verified audition imported with its exact receipt for offline evals. Use cue import audition FILE --quote ID --receipt FILE. No scene selection changes.

Quote one draft line using direction alone before creating a voice. Put private source text outside that line. Inspect both request paths and verify no surrounding prose, samples or cast metadata leak. Quoting cannot select a voice, advance the draft or authorize spending.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### CUE-179
Cue MUST quote a single dry original voice reading one dialogue line, glossary applied, even for a draft with no assigned voice or reference. Exclude surrounding prose, scene sounds, provider voice IDs and prior audio. Warn before purchase for short or risky durations, suggest a varied 6–20 word line, reject empty or over-25-word auditions. Match hosted and command requests. Produce distinct quote identities for different directions.

### CUE-180
Cue MUST convert a successful authorized audition to a whole immutable WAV with the selected voice, original digest and provenance, validating actual duration of 2–30 seconds. Never pad by repeating the source. Reject wrong job type, stale bytes and unauthorized replacement. Staged reference assignments require the same independent attachment permission on apply. Allow a separate listening-only comparison without generation permission. Reusing a prior audition after withdrawal requires fresh permission. Replaying an old edit never restores permission.

## Modified

## Removed

## Decisions

- `cue cast` uses the recording quote summary fields and puts the duration warning and line suggestion in `guidance`. `cue show QUOTE` for a casting quote adds the exact frozen compile-format job under `request`, which also serves as the model-input object in an offline receipt.
- Reject empty or overlong audition lines as `INVALID_AUDITION_LINE` with the cue ID. Reject a non-audition quote on audition import as `INVALID_AUDITION_JOB` with the quote ID, and an out-of-range decoded reference as `INVALID_REFERENCE_DURATION` with the take reference.
- A verified audition import returns its `take:` reference in `ref` and its `job:` reference in `job`. A reference made from it reports `source_take` and `source_job` alongside the existing original and derived audio digests. `cue reference take:ID --voice ID --purpose listening` attaches a local comparison from the retained audition.
- Hosted generation apply takes explicit caller permission via `--permit-generation VOICE=take:ID`, scoped to that voice and verified take. Preview can stage the assignment without permission, and listening-purpose apply needs no generation permission.
- Casting uses the pinned Seed route when available. Layered strategies use their Seed effects or ambience route, and casting otherwise uses the bundled OpenRouter Seed route.
- An offline import records one verified result per quote. An identical retry reuses the original take and job. Exact receipts for prior quotes remain valid evidence of a completed audition after the quote becomes stale or expires.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(179|180)_' -count=1 -v` built and failed on missing behavior for both IDs. CUE-179 reached the missing `cast` command and `production.audition` method. CUE-180 independently reached `import audition` using a real performance quote and its exact receipt and received `USAGE` instead of `INVALID_AUDITION_JOB`. The other conversion evals reached the missing cast prerequisite.
- The evals use synthetic PCM16 WAVs, exact request receipts, a fixed host clock and an offline transport. The tests assert complete sample equality for the reference and use single-frame offsets around both duration limits.
- The retained `packages/cue/api.go` already exposes the required boundary. The CLI can extend disposable `internal/entry/run.go`, `recording_quotes.go`, `reference.go` and `hosted.go`. The audition request and receipt can extend `internal/project/compile_scene.go`, `recording_quote_store.go` and `recording_receipt.go`. Reference staging and apply can use `internal/hosted/production.go`, `registry.go` and `internal/project/generation_reference.go`, `working_copy.go` and `run_commit.go`. All are implementation-writable and no stub is needed.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(03[123]|07[78]|10[12]|17[1278])_' -count=1` passed the existing regression suite for references, hosted apply and retry, edit recall, receipt validation and quotes.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify casting-auditions` passed the evals phase. Fireweed reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060 and CUE-117.
- Impl verification passed with `CGO_ENABLED=0 GOPROXY=off fireweed verify casting-auditions`. Fireweed reported the same five existing B02 case-count warnings. The spending-grant subcase skipped because `submit` belongs to a later change.
- The focused offline run for CUE-031–033, CUE-077–078, CUE-101–102, CUE-171–172 and CUE-177–180 passed. The initial stale-audio fixture could not replace the read-only audition original. Audition originals now use owner-only permissions and remain pinned by digest. The derived reference WAV remains immutable.
- A separate offline CLI smoke check passed for casting before setup, inspecting a stale quote, importing its exact historical receipt, retrying import, reading a legacy reference and granting scoped permissions for two voices in one atomic run. A first attempt at the two-voice apply with permission for only one voice left both bindings intact.

## Audit

No findings; checked CUE-179, CUE-180
## Provenance

- evals 2026-12-23T05:06:48.053145Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1144 failing=11 passing=1129
- audit 2026-12-23T05:07:19.525846Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T05:20:04.623136Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1147 failing=0 passing=1142

