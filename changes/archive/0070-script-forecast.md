---
module: cue
phase: applied
run: 20261223T041347-0739328d7ebca8f542c62a32
---

## Motivation

Tower needed a project estimate before attaching any of six voice recordings.

## Interface

cue estimate --script. Report integer USD micros. Offline historical rate presets are for reproducibility and must be labeled.

Test each layout with one complete directed draft missing cast bindings, one incomplete scene and one retired chapter. Confirm the first contributes to the known subtotal without a purchase-ready quote. Complete the second and verify the new total.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### CUE-174
Cue MUST price Seed performance as 2500 micros per second rounded up to a whole micro. Estimate milliseconds as 500 per spoken word after pronunciation, plus 1000 per dialogue line, pauses and sfx durations, at least through the latest timed effect or ambience end. Price isolated Seed sounds by requested duration only. Show the basis.

### CUE-175
Cue MUST price Drama using 10 micros per UTF-8 byte of directed text, including acting tags. Aggregate per-job and per-scene amounts in scene order across both layouts, before reuse. Require directed text but no voice attachments, Fish IDs, credentials or network. Disclose missing bindings, drafts and exclusions for cast, tests and retakes. Price fully directed active drafts and flag them. Exclude retired scenes. Incomplete direction yields a separate blocker.

### CUE-176
Cue MUST report partial known totals, blocked scenes and unknown job counts. Withhold a complete total when any are unpriced. Show suggested holds with 50 percent extra for duration jobs rounded up and exact text price otherwise. Never reserve funds or mint submittable requests here.

## Modified

## Removed

## Decisions

- The forecast lists active `scenes` in playback order and priced `jobs` within each scene in performance and then cue order. Scene rows use the `scene` reference, `draft`, and `known_micros`.
- Priced job rows use `estimate_micros`, `reserve_micros`, and a `basis` of `duration` with `duration_ms` or `utf8_bytes` with `utf8_bytes`. The historical Seed preset uses the same 2,500 micros per second for performance and isolated sound jobs.
- The project receipt uses `known_micros`, `total_micros`, and `unknown_jobs`. An incomplete total is omitted or null. Independent priced jobs still contribute when another job in their scene is blocked.
- `blocked_scenes` entries identify `scene`, `job`, `subject`, and `reason`. `missing_bindings` uses the existing strategy impact entries, and `exclusions` includes `cast`, `tests`, and `retakes`. The `rate_preset` label identifies the rates as offline and historical.
- The forecast follows the saved chapter order when present and appends newly active chapters in source order. Isolated jobs participate when the pinned strategy configures their generation route.
- Seed counts words with the transcript tokenizer after applying pronunciations and removing acting tags. Drama uses an empty card direction for a directed draft line whose voice is still unassigned.
- A Seed job whose estimate or suggested hold would exceed the integer USD micros range is blocked. An overflowing project subtotal returns `SCRIPT_FORECAST_RANGE`.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(174|175|176)_' -count=1 -v` compiled and reached `cue estimate --script` in every new case. The current command returned `USAGE` for CUE-174, CUE-175, and CUE-176. The reuse fixture successfully matched the synthetic bell recording in a second scene before calling the forecast.
- The evals use public commands and a recording transport that fails on any HTTP request. Each forecast uses an empty environment lookup and checks the project files for changes.
- Implementation can add a disposable forecast command and project calculator beside `packages/cue/internal/entry/compile.go` and `packages/cue/internal/project/compile_scene.go`. `packages/cue/internal/entry/run.go` and `help.go` are writable for routing and help. `packages/cue/internal/project/seed_direction.go`, `drama_direction.go`, and `seed_sound.go` are writable for sharing direction and duration inputs with compilation. The retained `api.go` boundary already accepts the command and needs no stub or interface change.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify script-forecast` passed the evals phase with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- In impl, the targeted CUE-174 through CUE-176 evals passed across both layouts, including project tree checks, partial totals becoming complete, and a previously matched sound still contributing to the forecast. `CGO_ENABLED=0 GOPROXY=off go run . --project /private/tmp/cue-forecast-help-no-project estimate --help` returned usage without opening a project.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify script-forecast` passed the impl phase with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
## Audit

No findings; checked CUE-174, CUE-175, CUE-176
## Provenance

- evals 2026-12-23T04:21:03.49441Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1125 failing=12 passing=1111
- audit 2026-12-23T04:21:28.668169Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T04:27:01.381952Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1125 failing=0 passing=1123

