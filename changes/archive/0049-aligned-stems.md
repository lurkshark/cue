---
module: cue
phase: applied
run: 20261222T201408-d551f8bebd9562b6be3af0c4
---

## Motivation

A producer must be able to audition an unscored edition and adjust an effect without changing speech.

## Interface

cue render SCENE DRAFT --stems; scene.mix.set_layers(edit); scene.mix.render(). Support a dry dialogue-only session and all four layer groups.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 6–9.

## Added

### CUE-123
Export aligned lossless dialogue, effects, ambience, music, unscored and master artifacts with the same frame count and a manifest of input hashes, ranges, gains and peaks. Quantized stems MUST sum exactly to unscored and then with music to master on unclipped material. Reject overflow without partially visible output.

### CUE-124
Committing a layered draft MUST make it the active mix for master and assembly. Changing only an effect gain leaves unrelated stems and all selected recordings byte-identical. Review impact MUST identify the changed mix and preserve unrelated approvals. Cold replays MUST match. Require repair authorization for affected issues on layer commits even when dialogue is unchanged.

## Modified

## Removed

## Decisions

- With `--stems`, the render receipt exposes `stems` keyed by `dialogue`, `effects`, `ambience`, `music`, `unscored`, and `master`. Each entry has the standard exportable `ref` and WAV `digest`, and the top-level render reference and digest identify the same master.
- The shared manifest retains the layered mix clock, source hashes and ranges, adds `gain_db` to each resolved layer, and reports each artifact's linear peak in `peaks` using the encoded PCM samples. All six artifacts cover the whole chapter clock, with silent stems for empty groups.
- Stem, unscored, and master sums must fit the signed PCM16 sample range. Report a failure as `MIX_OVERLOAD` with the scene as the subject.
- `scene.mix.set_layers(edit)` takes a dictionary with the same fields as a layered JSON draft. Layer edits are reported as `layers` in `impact.changed_fields` and use the existing scene-level listening entry, mix review stage, and repair-link diagnostics.

- Stem exports and committed layered mixes use the same grouped PCM encoding. Standalone layered draft previews without `--stems` retain the existing full-precision summation.
- A committed layered draft retains its resolved chapter clock and WAV in scene mix history. Clear existing placements and envelopes before staging a layered draft, then use the layered draft to change that mix.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(118|119|120|121|122|123|124)_' -count=1 -v` compiled and ran through the public facade with offline synthetic PCM. All five new top-level evals failed as expected. CUE-123 reaches the render command, which returns `USAGE` for `--stems`. CUE-124 reaches Starlark execution, which returns `SCRIPT_FAILED` because `SceneMix.set_layers` is missing. The CUE-118 through CUE-122 regressions passed.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify aligned-stems` passed the evals phase and accepted the fail-first evidence. It reported existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117. `git diff --check` passed.
- CUE-124 exercises the assembly input by joining the committed `scene.mix.render()` audio with a known gap through the existing hosted audio API in a fresh process. The program timeline command belongs to the later program-timeline change.
- Implementation can extend the writable argument and help handling in `packages/cue/internal/entry/run.go`, `mix.go`, and `help.go`, the layered renderer and artifact store in `packages/cue/internal/project/layered_mix.go` and `mix_artifact.go`, and PCM processing under `packages/cue/internal/media/`. Hosted staging and commits can extend `packages/cue/internal/hosted/placements.go` and `registry.go` and the writable project working-copy, commit, impact, review, and repair files. The retained facade compiles without stubs.
- Implementation passed the public CUE-118 through CUE-124 evals with `CGO_ENABLED=0 GOPROXY=off`. The aligned-stems cases verify exact PCM sums and peaks, atomic overload rejection, cold master and assembly replay, preserved recordings and approvals, and issue-specific authorization for an effect gain edit. An offline test run using a temporary Go overlay also confirmed that applying an identical layered draft or reverting to the starting draft within one run preserves the revision and review identity.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify aligned-stems` passed the implementation phase. It reported the same five existing B02 case-count warnings listed above. `git diff --check` passed.

## Audit

No findings; checked CUE-123, CUE-124
## Provenance

- evals 2026-12-22T20:21:07.905713Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=842 failing=9 passing=833
- audit 2026-12-22T20:22:00.688994Z agent=codex fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T20:32:25.897506Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=842 failing=0 passing=842

