---
module: cue
phase: applied
run: 20261231T004403-d671e1667daf556e738ccdd7
---

## Motivation

The last scene of a 27-scene drama asked for a three-second pause after the final line. The recording ended almost as soon as the line did. `check` called the take usable, and the missing pause was only found while finishing the program. A director should learn this while the scene is being reviewed, when a retake or an edit is still easy to choose.

## Interface

In `check SCENE`, the `performance` job of an integrated scene that ends in a pause has `final_pause`:

- `cue`, `requested_ms` and `status`, which is `short`, `met` or `unclear`.
- `available_ms` and `evidence`, unless the status is `unclear`.
- `listen_args`, which play the end of the take.

## Added

### CUE-354
For a usable selected take, `check SCENE` MUST compare the pause that ends the scene with the sound left after the last audible event in the take. A scene ends in a pause if no dialogue or effect cue follows its last pause. Pauses in a row are added together, and `cue` names the first. Layered scenes, other scenes, and missing or damaged takes have no `final_pause`.

### CUE-355
The status MUST be `short` if less than half of the requested time is available, and `met` otherwise. A take whose last word is followed by 100 ms is `short` for a request of 3,000 ms, and one followed by 3,000 ms is `met`.

### CUE-356
A confirmed end of the last dialogue cue from `mark` MUST be used if that cue is the last sound in the scene, with `evidence` `mark`. Otherwise the end is measured from the quiet that runs to the end of the take, with `evidence` `measured`. A mark on another take or on changed audio isn't used.

### CUE-357
If there is no such mark and the take doesn't end in measurable quiet, the status MUST be `unclear`, with no `available_ms`. This covers background sound that hides the end of the speech, and a take that stops while something is still sounding. `check` never reports either as `short`.

### CUE-358
`listen_args` MUST play from before the last audible event to the real end of the take, or the last seconds of the take if the status is `unclear`. Playback adds no silence to the end.

### CUE-359
A short or unclear pause MUST NOT change the job's `status`, the exit code, `next_args`, readiness, an approval, an issue or listening coverage. The comparison describes the raw take. An edit or a program that adds silence doesn't change it.

## Modified

## Removed

## Decisions

- final-pause: The limit is half of the requested time because a generated performance doesn't time a pause exactly. The report gives both numbers, so a director can apply a stricter one.
- final-pause: A transcript isn't used as evidence. Its segment times are estimates, and a segment often runs past the last word.

## Notes

From issue #55. Pauses inside a scene, effects and other directions are left out.

`ListeningSpans` with `endings` in `media/listening_spans.go` finds quiet below -50 dBFS RMS. In a test it found the last word exactly, with 100 ms to 3,000 ms of room tone after it at -55 dBFS or lower. With background sound at -42 dBFS or louder it gave the end of the file instead. A take that has no quiet at its end must therefore be `unclear`.

`CheckRecordings` in `project/recording_check.go` already decodes the take while it holds the catalog. Avoid making that hold longer.

For the evals, use synthetic takes with the same speech and different endings: 100 ms and 3,000 ms of room tone, background sound that doesn't stop, and a take that stops on the last word. Add one with a mark in the background sound case.

The public command evals in `packages/cue/evals/final_pause_test.go` use the same synthetic voiced bursts for each take and verify terminal quiet through `cue analyze`. They cover consecutive pause cues, the 1,490 ms and 1,500 ms boundary for a 3,000 ms request, marks on selected and alternate takes, an effect after a marked line, a clipped last word, continuous background, a fractional final frame, and unchanged workflow state with silence added in an edit or program.

Fail-first verification used `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off go test -mod=readonly ./packages/cue/evals -run '^Test_CUE_35[4-9]_' -count=1 -v`. All six spec IDs failed because the usable `performance` job omitted `final_pause`. Controls passed for layered scenes, scenes without a closing pause, and a changed recording with a prior mark. The short and unclear fixtures retained the expected review action and existing records, and their program renders and scene edits added the intended silence before the failing pause assertions.

The implementation can change `packages/cue/internal/project/recording_check.go` for the selected raw job and the advisory result (CUE-354 and CUE-359), `packages/cue/internal/project/take_marks.go` for take-bound mark evidence (CUE-356), and `packages/cue/internal/media/probe.go` and `packages/cue/internal/media/listening_spans.go` for terminal quiet and its comparison with the requested time (CUE-355 through CUE-357). `packages/cue/internal/entry/run.go` can supply scoped playback arguments from the measured or confirmed source interval (CUE-358).
## Provenance

- evals 2026-12-31T00:52:15.184924933Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1813 failing=26 passing=1787
- audit 2026-12-31T00:52:43.243013927Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T00:59:55.15217963Z agent=manual fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1813 failing=0 passing=1813

## Audit

No findings; checked CUE-354, CUE-355, CUE-356, CUE-357, CUE-358, CUE-359
