---
audit_rounds: 1
module: cue
phase: applied
run: 20270101T040216-96437f79856f282118685050
---

## Motivation

The same sound belongs in many scenes, at positions that have to follow the words around them. Agents have had to copy digests into pins so that Cue could notice when a performance changed. Cue can remember that itself.

## Interface

- `scene.place(audio, id=, ...)` returns a placement. Its position is one of `at_ms=`, `after=line`, `before=line` or `at=marker`, with an optional signed `offset_ms=`. It also takes `gain_db=`, `pan=`, `fade_in_ms=`, `fade_out_ms=` and `replace_ms=`.
- A placement has `set_gain`, `adjust_gain`, `set_position`, `set_audio`, `confirm_timing` and `remove`. `scene.placement(id)` returns one and `scene.placements` lists them. `scene.placements(sound_id)` filters.
- `scene.add_envelope(id=, start_ms=, end_ms=, gain_db=, fade_ms=)`, `scene.envelope(id)` and `scene.envelopes`. An envelope has `set`, `confirm_timing` and `remove`.
- `scene.mix.render()` returns the scene with everything placed.

## Added

### CUE-491
One sound MUST be placeable any number of times, each with its own position, level, pan and treatment. The scene grows to include the last tail. A placement reports its resolved start, end and sound.

### CUE-492
`adjust_gain` MUST add decibels and `set_gain` replace them. Changing, replacing or removing one placement leaves the others alone. A repeated ID or an invalid setting fails and names the placement.

### CUE-493
A placement MUST follow its anchor through edits of the scene. `after=line` starts the sound `offset_ms` after the line ends, `before=line` starts it `offset_ms` from the line's start, and `at=marker` starts it `offset_ms` from the marker. A position from `at_ms` stays where it is. If the anchor has no confirmed position, or was cut or duplicated, the placement is unresolved.

### CUE-494
An envelope MUST change the scene's own sound inside its interval and leave placed sounds alone. It has an ID and can be listed, changed, moved, confirmed and removed like a placement. A repeated ID or an interval that overlaps another envelope fails.

### CUE-495
When the performance under a placement or an envelope with a fixed time changes, the timing MUST be flagged in the impact until the agent calls `confirm_timing` or moves it. Adding a sound or an envelope doesn't flag others.

### CUE-496
A scene with an unresolved or flagged placement or envelope MUST fail `cue check` and `cue render` with its ID and reason. It can still be saved, played with its last good timing, and worked on.

### CUE-497
A mix that exceeds full scale MUST be reported by `cue check` and refused by `cue render` with `MIX_OVERLOAD`, the position, and the reduction that would fit. It can be saved, since saving measures nothing.

### CUE-498
`review.compare(before, after, around=ID)` MUST find that placement in both renders and play it with the sound around it. If it isn't in both, the call fails and asks for `start_ms` and `end_ms`.

### CUE-499
Listening coverage of a scene's mix MUST carry over to a later version exactly where the audio is unchanged, including where it moved. A changed level, sound or gap needs another listen only where it can be heard. A report on a preview doesn't count for the applied scene.

## Modified

## Removed

## Decisions

- Check a scene mix for overload after summing the performance and all placements.

- Any net change to a placement's settings requires a new review of the mix, even if the resulting audio is identical. A scene approval covers the exact committed mix.

- Apply a placement's offset after mapping its verified source position onto the output clock.

- A placement keeps the confirmed range and exact take it was anchored to. Confirming new timing for that line or marker never moves existing placements silently.

- A placement offset can be negative if the resolved sound still fits within the scene timeline.

- A placement that replaces dialogue silences it from the placement's resolved start, for a span that fits within both the trimmed direct sound and the remaining dry scene. Warn that dialogue underneath can be affected.

## Notes

From #72: a timed edit remembers the digest of the performance it was made against. For an integrated scene that is the selected take and its edit. For a layered scene it is the dialogue. No script or output shows that digest as something to copy.

- The three offline public command eval files from the prior draft cover CUE-491 through CUE-499 using temporary stereo PCM. They check playback samples, timing, diagnostics, and listening coverage. The focused run on the 0174 base compiled with `CGO_ENABLED=0` and provider credentials unset. Every new ID failed on the missing `scene.place` operation, except CUE-494, which failed on the missing `scene.add_envelope` operation.
- The existing CUE-432 line-anchor case, CUE-470 placement-ledger subtest, and CUE-490 finished-render case skipped on the baseline and become active once `scene.place` appears in help. `Test_CUE_499_SceneApprovalBindsTheExactCommittedMix` remains gated on `project.decide` from 0177 (`policy-and-decisions`). Two CUE-499 cases independently exercise the reachable mix review and listening behavior.
- The prior CUE-498 challenge recorded that the proposed mix was indexed at 4300 ms using a first stereo page of 3500 ms, which follows CUE-455. The corrected fixture fetches both 6400 ms mixes by audio ID using `--stereo --page N`, verifies identical PCM across the exact 2-second overlaps required by CUE-456, and removes the duplicated frames. It retains the sample comparisons between each reel segment and its own render around the 1900 ms and 4300 ms placements.
- The prior attempt also found that `recordingWAV` generates `level + i%103` for nonzero levels. The old CUE-499 positive fixture left a residual against the constant -2000 tap, so changing both gains changed the PCM. The corrected fixture writes constant +2000 into every frame of both channels. It retains the exact sample comparison and the assertions for review identity and impact.
- An independent offline probe on the 0174 base verified all samples of a 6400 ms stereo clip reconstructed from three pages by audio ID. It also verified that every sample of the generated positive clip is +2000 and that every sample of the imported tap is its exact inverse.
- The public command facade exercises the change as written. The implementation can use the writable `internal/scripthost` bindings, `internal/project` staging, timing, playback and review state, `internal/media` audio operations, and `internal/command` check and render handlers.
- The CUE-497 audit correction stages and applies the overloading placement with an effective one-frame audio budget and audio statistics enabled. Both commands must report zero decoded frames and validation passes. The existing check and render assertions still require the applied mix to report overload. The focused offline eval compiled on the 0174 base and failed at the first `scene.place` call because that operation is absent.
- The implementation restores the prior placement and envelope work on the audited base. The offline run `go test ./packages/cue/evals -run '^Test_CUE_(432|470|490|49[1-9])_' -count=1 -v` passed all active cases with `CGO_ENABLED=0` and provider credentials unset. This includes the previous placement gates, zero decoded frames during CUE-497 staging and apply, the paginated CUE-498 comparisons, and the sample-identical CUE-499 setting change. The CUE-470 decisions subtest and the CUE-499 scene approval case skipped because `project.decide` belongs to 0177.
## Provenance

- evals 2027-01-01T04:06:36.054968144Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=540 failing=21 passing=503
- audit 2027-01-01T04:07:09.003186251Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T04:09:34.004958735Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=540 failing=21 passing=503
- audit 2027-01-01T04:10:01.447190401Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T04:12:33.754712682Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=542 failing=0 passing=529

## Audit

No findings; checked CUE-491, CUE-492, CUE-493, CUE-494, CUE-495, CUE-496, CUE-497, CUE-498, CUE-499
