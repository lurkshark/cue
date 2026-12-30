---
module: cue
---

## Motivation

The last scene of a 27-scene drama asked for a three-second pause after the final line. The recording ended almost as soon as the line did. `check` called the take usable, and the missing pause was only found while finishing the program. A director should learn this while the scene is being reviewed, when a retake or an edit is still easy to choose.

## Interface

In `check SCENE`, the `performance` job of an integrated scene that ends in a pause has `final_pause`:

- `cue`, `requested_ms` and `status`, which is `short`, `met` or `unclear`.
- `available_ms` and `evidence`, unless the status is `unclear`.
- `listen_args`, which play the end of the take.

## Added

### new:final-pause-report
For a usable selected take, `check SCENE` MUST compare the pause that ends the scene with the sound left after the last audible event in the take. A scene ends in a pause if no dialogue or effect cue follows its last pause. Pauses in a row are added together, and `cue` names the first. Layered scenes, other scenes, and missing or damaged takes have no `final_pause`.

### new:final-pause-status
The status MUST be `short` if less than half of the requested time is available, and `met` otherwise. A take whose last word is followed by 100 ms is `short` for a request of 3,000 ms, and one followed by 3,000 ms is `met`.

### new:final-pause-evidence
A confirmed end of the last dialogue cue from `mark` MUST be used if that cue is the last sound in the scene, with `evidence` `mark`. Otherwise the end is measured from the quiet that runs to the end of the take, with `evidence` `measured`. A mark on another take or on changed audio isn't used.

### new:final-pause-unclear
If there is no such mark and the take doesn't end in measurable quiet, the status MUST be `unclear`, with no `available_ms`. This covers background sound that hides the end of the speech, and a take that stops while something is still sounding. `check` never reports either as `short`.

### new:final-pause-playback
`listen_args` MUST play from before the last audible event to the real end of the take, or the last seconds of the take if the status is `unclear`. Playback adds no silence to the end.

### new:final-pause-only-reports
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
