---
audit_rounds: 1
module: cue
phase: applied
run: 20270101T063309-17e1ceaa9f91e6d02308c8a2
---

## Motivation

A program needs one set of delivery settings that a check, a render and a script all use. `cue check` and `cue render` then measure and store the finished program.

## Interface

- `program.set_delivery(loudness=, true_peak=)` or `set_delivery(gain_db=, peak=)`.
- `cue check [REF ...]` and `cue render [REF ...]`. `REF` is `scene:ID` or `program`. Without one, both take the whole project.
- `cue render` returns `render:ID` for each result. `project.renders`, `render.audio`, `render.scenes`.
- `program.master()` returns the finished program as audio.

## Added

### CUE-545
`cue check program` MUST return the length, digest, loudness and peaks, each scene's range and every problem, and keep no render. `cue render program` returns the same values for the same project, and keeps the master and each scene.

### CUE-546
Delivery settings MUST belong to the program, so a check, a render and a script use the same ones. Without settings the level isn't changed. Audio that exceeds full scale or the peak setting is refused with the gain that would fit.

### CUE-547
A check and a render MUST report loudness and true peak for the finished program and for each scene's part of it. They inform and never block.

### CUE-548
With a loudness target, the delivered program MUST meet it within 0.5 LU and stay under the true peak ceiling. A target that can't be reached fails with `LOUDNESS_UNREACHABLE` and the loudest one that can.

### CUE-549
A loudness target together with a gain, or a value outside its range, MUST fail in the script with `INVALID_DELIVERY` and the allowed range.

### CUE-550
`cue listen` MUST accept `program` and `render:ID`, and with `--scene ID` or `--stem NAME` that part of a render. A page of a stored render is played from its file, however long it is. `review.occurrences` accepts `render.audio`.

### CUE-551
`program.master()` MUST return the program with its delivery settings applied, with the same samples as `cue render program`. If that is more work than a script may do, `LIMIT_EXCEEDED` names `cue render`.

## Modified

## Removed

## Decisions

- A saved render stays playable and exportable after its inputs change, and is marked stale.

- Missing or altered audio fails a program check, which still reports everything it found. Stale approvals and billing holds never make intact audio fail.

- A render records the takes used in each chapter, so a later change of selection can be traced.

- A lost or altered take that the program doesn't use has no effect on whether a delivery is sound.

- Storing a program keeps its chapters in render storage even when the bytes match an original. A missing original leaves the saved chapter playable.

- Calling `program.set_delivery()` clears the settings. Fixed gain defaults to unity with a full-scale sample peak ceiling. A loudness target with no specified true peak uses -1 dBTP.

## Notes

- Offline command evals exercise program check and render, default and multiple references, committed delivery settings and gain-to-fit diagnostics, exact master and chapter samples, meters on the finished timeline, loudness limit failures, invalid settings, and script exhaustion. Saved render cases cover chapter take provenance, staleness, exact occurrences, a named stem, and a fifth stereo page with the original removed and a fresh playback cache. The earlier CUE-532 case keeps its chapter assertions and exports after selecting a different take once `deliver` supplies that route.
- With `CGO_ENABLED=0` and provider credentials unset, the focused command `go test ./packages/cue/evals -run 'Test_CUE_(532_DeliveredChapter|54[5-9]|55[01])' -count=1 -v` compiled and failed for each new ID. CUE-545 and CUE-547 reached the missing program command, CUE-546 reached the missing program check or settings method, CUE-548 and CUE-549 reached the missing settings method, CUE-550 reached the missing program and stem listening routes, and CUE-551 reached the missing mastering method. The preceding CUE-532 case skipped at its existing `program.master` help gate. A separate offline meter control put the reachable fixture at -16.178 LUFS and -6.013 dBTP and the steady-tone maximum at -9.0 LUFS.
- The public fixture verifies intact audio despite stale approvals and both missing and altered unselected takes. Use the first public billing-hold fixture in `submit-orders` to show that an open hold does not block check, then retain that coverage with the explicit open-hold reporting in `sync-charges`. The hold cannot be created through a public command in this phase.
- Keep the implementation in the disposable `packages/cue/internal/command`, `packages/cue/internal/project` and `packages/cue/internal/scripthost` files. The command routes, program and retained audio, and script bindings can be added without changing `api.go`.
- The audit correction requires both `check program` and `render program` to identify the missing and altered takes in one response. The invalid gain diagnostic must state the finite linear multiplier requirement. The loudness and gain conflict must report that gain requirement and the loudness bounds of -40 to -5 LUFS.
- With `CGO_ENABLED=0` and provider credentials unset, `go test ./packages/cue/evals -run 'Test_CUE_(545_AFailedCheckReportsAllAffectedInputs|549_InvalidDeliveryFailsInsideTheScriptWithItsAllowedRange)$' -count=1 -v` compiled and failed on the pre-implementation baseline. Both CUE-545 command routes returned `USAGE` because program targets were absent. All CUE-549 cases reached the missing `program.set_delivery` method.
- Implementation uses the committed script arrangement for command delivery and snapshots the catalog before opening source media. Check and render stream finished PCM through the same delivery processing as `program.master()`. Render metadata and chapter takes stay with the retained WAVs. The catalog write publishes only the receipts after the WAV files are ready.
- The offline focused evals for CUE-545 through CUE-551 pass. The CUE-532 chapter gate passes for the retained master and its chapter slice. The export subtest skips until `deliver` exposes export. The earlier help, recording checks, scene render, scene placement and program evals also passed with `CGO_ENABLED=0` and provider credentials unset. The default check retains the prior timing diagnostic and the overloaded scene and frame.
## Provenance

- evals 2027-01-01T06:43:19.584204357Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=748 failing=29 passing=714
- audit 2027-01-01T06:43:55.544077344Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T06:48:21.457065492Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=750 failing=31 passing=714
- audit 2027-01-01T06:48:44.311905103Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T07:07:36.014427593Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=751 failing=0 passing=746

## Audit

No findings; checked CUE-545, CUE-546, CUE-547, CUE-548, CUE-549, CUE-550, CUE-551
