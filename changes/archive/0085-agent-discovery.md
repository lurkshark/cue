---
module: cue
phase: applied
run: 20261223T104828-4efd708a3753a3402a44545e
---

## Motivation

Directors missed term auditions, paired timing checks and reusable alternatives despite their existence. Surface them where they matter.

## Interface

cue help workflows, cue help TOPIC, cue api all, cue next and stage-specific guidance. Test inline examples against a real temporary project.

Follow first-listen guidance from a fresh project with a take and zero issues. Verify discovery of the report action without a help search, correct authority under each policy, and unchanged playback, decision and approval state until explicitly recorded.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 1, 3, 7, 9, 12.

## Added

### CUE-209
Cue MUST expose discoverable paths for adaptation, casting, optional term quotes, timing pairs, pre-retake preservation, issue choice, correction, layered assembly, publication and billing recovery. Supply at least one concrete safe command per workflow with placeholders distinguished from valid arguments. Explain the four independent authority checks. A first-time listener MUST be able to reach the remedy comparison and decision flow directly from playback without a preexisting issue.

### CUE-210
Offer executable embedded examples for a three-option repair, a location-dependent recurring sound and an audit of outdated voice attachments. Examples MUST run on documented synthetic data in preview without grants or prior scripts. Return labeled evidence and a bounded summary. Provide one-step lookup from related command help.

## Modified

## Removed

## Decisions

- Workflow help uses the command-help `examples` format for literal sample invocations. The sample production uses scene `01`, dialogue cue `opening` with the phrase `river gate`, and sound cue `bell`. The timing example gives both raw positions, and the preservation example names the current performance. Commands that need a live issue version, render reference, or job reference explain how to obtain the value.
- `cue api all` indexes the embedded preview examples as `examples.repair`, `examples.recurring_sound`, and `examples.voice_attachments`. Help for `issue`, `reel`, and `reference` links to the respective API topic, which gives the runnable `args` and `stdin` and describes the synthetic prerequisites in `requires`.
- The repair example uses a synthetic performance in scene `01` and returns three individually labeled options with matching summary labels. The recurring sound example uses one dry `bell` asset and auditions the same sound in `Sorting Office` and `Open Pier` with distinct treatment based on the scenes' location metadata.
- The voice attachment audit reports the selected takes with superseded attachment digests in `outdated` and local takes without a request receipt in `unassessed`. Evidence identifies the scene and take, and outdated rows include `used_digest` and `current_digest` for the audited `voice`.

- The attachment audit uses the most recently bound receipt when a take has several. It shows the first 20 rows per category in scene order and includes the full counts.

## Notes

- The public evals run through the retained command boundary with offline transports and only simulated credentials where a helper supplies them. The synthetic WAVs and offline receipt fixtures are generated locally. Billing workflow examples run on a project with zero confirmed charges, holds, and available micros.
- The first-listen fixture replays all 16,001 mono frames at 16 kHz from SHA-256 `366ae187b65d333b4a6caccf16285b46d13e63ac883fcb3924502bfafcda9379`. Issue playback covers `[13648,16001)` on the same clock. Only the explicit heard command records those 2,353 frames, and only the explicit approval changes the take's approval state. The pending issue competes with a closing scene that still needs a recording.
- The focused run reached the missing behavior in both IDs. `help workflows` and `api all` return unknown-topic diagnostics, and command help lacks the three example lookups. Direct take playback lacks current policy authority and comparison guidance. The first review page already guides the listener through the report and remedy sequence under all three policies.
- A separate offline smoke run verified the underlying commands for all ten workflows. It replayed the timing plan with a +520 ms line-minus-sound offset, reopened the named performance, and checked a 192,000-frame layered program with SHA-256 `47781a1af45c48b94c69c33f9bf4e18e57c5fd23b94ed778c79784f78168efa8`.
- Implementation can extend `packages/cue/internal/entry/{help,listen,review,issues,resume,hosted,builtin_recipes}.go` and `packages/cue/internal/hosted/registry.go`. The existing receipt input storage in `packages/cue/internal/project/recording_receipt.go` can support the attachment audit's historical evidence. The retained command boundary needs no stub.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify agent-discovery --json` passed the evals gate under the ordinary `TMPDIR`. The report recorded 1,347 passing cases and nine expected failures limited to CUE-209 and CUE-210. Both saved-copy spending evals and the casting permission regression passed. Fireweed reported the five existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- Initialize an empty gap list explicitly so the layered setup generates valid Starlark and reaches the workflow checks.
- The implementation passed all six first-listen cases across direct playback and first-page review under delegated, consultative, and autonomous policy. Coverage and approval changed only after explicit commands.
- A separate temporary project ran all eleven help invocations across the ten workflows. The timing reel measured 49,600 mono frames at 16 kHz with a +520 ms line-minus-sound offset. The layered program measured 192,000 frames. Charges, holds and available micros were all zero, with zero jobs or approval events.
- The repair example replayed an original and three distinct stereo options at 48 kHz with 62,400, 64,320, 67,200, and 71,040 frames. The recurring bell replayed 17,184 frames at Sorting Office and 15,360 at Open Pier. The attachment audit returned one outdated and one unassessed take. State snapshots were identical after all three previews.

## Audit

No findings; checked CUE-209, CUE-210
## Provenance

- evals 2026-12-23T10:52:15.381694Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1356 failing=9 passing=1347
- audit 2026-12-23T10:52:51.764477Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T10:55:11.881836Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1369 failing=0 passing=1369

