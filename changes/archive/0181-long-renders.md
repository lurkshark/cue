---
module: cue
phase: applied
run: 20270101T073649-dba7a4c0d25fe4d978279fb5
---

## Motivation

Measuring an hour of audio takes longer than a script may run. `cue check` and `cue render` show progress and keep finished parts, so an interrupted run continues where it stopped. While they work, everything else has to keep working.

## Interface

- `cue check` and `cue render` write progress to stderr and reuse finished parts.
- `cue check render:ID --cold` computes a render again from the originals.

## Added

### CUE-552
Repeating a check or a render of an unchanged project MUST reuse the finished parts and decode no source. After a change to one scene, only that scene and what overlaps it is computed again.

### CUE-553
A finished part that is missing or damaged MUST be computed again without being asked. No cached part ever changes a result.

### CUE-554
A cold check MUST compute a render from the original recordings without cached parts, and report whether it is identical.

### CUE-555
While a check, a render or a long listen computes audio, other commands MUST be able to read and change the project, and a provider's recording can arrive.

### CUE-556
A check or a render MUST describe the project as it was when it started, and give that revision. If the project changed meanwhile, the render is kept and marked as out of date.

### CUE-557
`cue check` and `cue render` MUST write progress to stderr at least every five seconds, with the part and the share done. Stdout has only the final result.

### CUE-558
After an interrupted check or render, running it again MUST reuse every part that was finished. Two at the same time both succeed, and neither sees a partial file.

### CUE-559
Checking and rendering a one-hour program with 40 scenes MUST work within 512 MiB of memory.

## Modified

## Removed

## Decisions

- Identify a finished audio part by its inputs and the renderer version, and verify its bytes before reuse.
- Ordinary progress starts after one second and continues at least every four seconds while work is active. `CUE_AUDIO_STATS=1` starts progress immediately and includes completed parts on short commands.
- A cold check reopens the retained render's historical sources and bypasses all disk caches. Within the same invocation, identical sections can share audio independently computed from those originals.

## Notes

Cached parts belong to the project and can be deleted at any time. Keep the snapshot approach from `packages/cue/internal/project/program_inputs.go`, which reads the catalog first and computes audio without holding it. Any temporary copy of project data must be readable only by the user and removed when the command ends.

Limiting is slow: one minute of audio with constant peaks took about 1.5 seconds for each pass. For evals of an hour, use quiet audio that needs no limiting. Use at most two minutes of audio to test limiting.

The offline evals use the public command boundary. Cache coverage observes the finished and reused frame ranges and decoded source frames, changes a scene between two overlaps, and checks recovery from deleted parts and same-length damage to audio payloads while preserving their indexes. Cold verification compares the recomputed digest and then makes one historical original unavailable. Linux concurrency coverage stops the audio process on an open retained-source descriptor, completes an independent read and a commit that imports and selects a take, and releases the audio process. It covers program and scene checks, renders and listens, plus a cold verification.

The previous audit found that the CUE-555 local import did not exercise delivery of a provider response. The approved public route compiles the scene with `production.compile` (0184), creates an order with `production.order` and authorizes it with `cue budget` and `cue grant` (0185), then records the response from `cue submit ORDER` (0186). `Test_CUE_555_ProviderRecordingArrivesDuringAudioWork` uses that route and allows the response to arrive through `cue.RunWith` while a real scene check, render or listen is paused on its original recording. The injected HTTP transport returns synthetic MP3 bytes and receives a fake key supplied only by the injected environment lookup. A separate command reads the new take's digest and plays it before the paused audio command resumes. The case uses the existing `requireScriptHelp` guard for `submit`. It must run when verifying submit-orders and afterward. The local read and apply cases run at 0181.

The previous audit found that CUE-558 accepted any single reused range after interruption. The updated eval interrupts on a progress write after multiple named parts reach disk, records their identities, and starts two resumptions from a shared barrier. Each invocation must cover the entire known frame interval of every completed chapter with reuse, report no recomputation in those intervals, and account for original source decoding only in the recomputed ranges. The saved render and its samples must agree across both invocations.

The progress evals time complete stderr messages during short and long audio work and validate stdout as one JSON object. The one-hour fixture has 40 ninety-second scenes sharing one quiet nonzero recording and a short, quiet repeating layer. The fixture uses an early modest peak so the exact peak meter can use its bound on the quieter remainder. The eval reads the Linux child process's peak RSS, measures both fresh and repeated commands, and verifies the retained hour with a fresh cold pass.

The fail-first runs use `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_55[2-9]_' -v -count=1 -timeout=10m` with subsets for the ordinary cases and hour fixture.

- CUE-552 and CUE-553. The baseline returns no cache work and leaves no finished delivery parts to reuse, remove or damage.
- CUE-554 and CUE-555. The baseline rejects `check render:ID --cold`. In the fresh targeted run all six ordinary program and scene routes permitted a separate read and the commit of a newly arrived local take while processing was paused. The provider case reported its `submit-orders` skip and the cold concurrency case failed on `USAGE`.
- CUE-556. The latest verification passed the single-reference check. The multi-reference check and render each returned audio and a revision from after the concurrent edit. Both render routes failed the stale-status assertion, and the multi-reference render also saved the wrong revision and frame count. The saved stale-render control remains in the eval.
- CUE-557 and CUE-558. The previously verified twelve-minute fixture took 14.21 seconds to check and 18.53 seconds to render with no progress. In the fresh targeted run both baseline commands exited before reporting multiple published parts.
- CUE-559. The latest expanded hour eval took 287.63 seconds. Both fresh commands passed their memory assertions. The repeated check and render each measured 44.7 MiB peak RSS and failed because neither reported reuse, recomputed ranges or source decode work. Cold verification of the saved render failed with `USAGE`.

The existing CUE-389, CUE-390, CUE-545 and CUE-550 evals passed after extending their subprocess harness. The latest Fireweed report confirms fail-first coverage for every ID from CUE-552 through CUE-559. It also recorded `LIMIT_EXCEEDED` on `time_ms` in the existing `Test_CUE_395_DefaultScriptTimeAndCatalogWaitAreIndependent`. All five isolated repeats passed in 0.56–0.67 seconds each with `CGO_ENABLED=0` and provider keys unset. The failure did not reproduce in isolation.

The implementation can edit the delivery command and dispatch in `packages/cue/internal/command/`, the delivery and snapshot paths in `packages/cue/internal/project/`, and the retained program artifact and cache code. The evals need no frozen Go interface changes or stubs.
The implementation takes one private catalog snapshot before processing any references. Program PCM parts publish atomically at scene, overlap and placement boundaries, and include the renderer version, the effective inputs and a checksum. Scene checks cache their completed verification, and scene renders cache verified WAV parts. The program cache retains whole-program measurement and mastering results where those depend on the whole signal. Program delivery streams verified sections and keeps repeated audio in one physical part, so the amount of working memory does not grow with program duration.

Targeted subprocess tests exercised multi-reference snapshots, local provider-independent concurrency, cache damage and deletion, interruption and simultaneous restarts. A separate temporary test overlay verified progress without the diagnostic environment variable, warm scene checks and renders, cold scene digest reproduction, sample equality with the script master across joins and two intersecting program ducking windows, and stale status on both output and stored receipts when a concurrent edit happens during the second of two scene renders. The provider submission case remains guarded until the submit-orders change supplies that route.

The targeted suite passed CUE-389, CUE-390, CUE-490 and all available cases from CUE-545 through CUE-559 with `CGO_ENABLED=0` and provider keys unset. The Linux one-hour, 40-scene test took 74.98 seconds in total. Each measured child peaked at 45.3 MiB RSS. Fresh check and render took 25.204 and 24.411 seconds, warm check and render took 153 milliseconds and 1.234 seconds, and independent cold verification took 18.560 seconds.

## Provenance

- evals 2027-01-01T07:51:21.364961437Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=787 failing=26 passing=755
- audit 2027-01-01T07:51:51.349937775Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T08:13:06.159069606Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=787 failing=0 passing=781

## Audit

No findings; checked CUE-552, CUE-553, CUE-554, CUE-555, CUE-556, CUE-557, CUE-558, CUE-559
