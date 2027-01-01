---
audit_rounds: 1
module: cue
phase: applied
run: 20270101T023916-547d51ee02c6d5ae9461bd96
---

## Motivation

Before listening, an agent narrows down where to listen. #59 asked for script access to every analysis. In the design these are functions that also work on a loose file. One name can also be spoken in ten scenes by four voices, and agents need to hear every use side by side, with or without a transcript.

## Interface

- `review.analyze(audio, start_ms=, end_ms=)` returns levels, quiet spans, tones and attacks.
- `review.windows(audio, focus=)` returns ranges to listen to. `focus` is `endings`, `attacks`, `tones` or `quiet`.
- `review.find(sample, audio)` returns places that resemble a sample.
- `take.set_mark(name, start_ms, end_ms=)` confirms where a line or an event is. `take.marks` lists marks and `take.marker(name)` returns one.
- `cue check scene:ID` adds `final_pause`.

- `take.set_transcript(data)` attaches a transcript with word or segment times. `take.transcript` returns words, estimated line positions and differences from the script.
- `review.term(term, at=)` and `review.voice(voice, at=)` return the uses of a term or the lines of a voice with their audio where a position is known.
- The built-in recipes `@builtin/compare-term` and `@builtin/compare-voice` play them.

## Added

### CUE-468
`review.analyze` MUST measure any audio value, including staged edits and files outside a project, and report times from the start of that value. Without a range it covers the whole value.

### CUE-469
`review.windows` MUST return labeled ranges with their positions, ready to pass to `listen`. Endings include the last spoken passage. Silence has no events.

### CUE-470
`review.find` MUST rank the matches and mark weak ones as uncertain. A match is never treated as a placement, a mark or a decision.

### CUE-471
For an effect and a line of the same scene, `review.gap(scene, effect, line)` MUST return the planned and the actual distance in signed milliseconds, positive when the effect comes first, and say whether each position is confirmed, estimated or unknown.

### CUE-472
A mark MUST belong to one take, at positions on that take's own clock. Marks on dialogue lines and on named events are kept through restarts. A mark outside the recording fails.

### CUE-473
When a scene ends in a pause, `cue check` MUST compare the requested pause with the sound left after the last audible event of its selected take. Pauses in a row add up, and music cues don't count. Layered scenes and damaged takes have no `final_pause`.

### CUE-474
The pause MUST be `short` if less than half of it is there and `met` otherwise. It is `unclear` when the recording doesn't end in measurable quiet. A confirmed mark for the last line is used before a measurement.

### CUE-475
A short or unclear pause MUST NOT change the exit code, readiness, an approval or an issue. The report has audio from before the last event to the real end of the take.

### CUE-476
`take.set_transcript` MUST accept `{"segments": [{"start_ms", "end_ms", "text"}]}`, where a segment can be a single word, and attach it to that exact take. Its words are matched to the scene's lines in order, and repeated phrases keep their own positions. Times that contradict each other or lie outside the recording fail.

### CUE-477
Differences MUST be listed as substitutions, omissions and additions with their line, voice and range. A position from a transcript is marked as estimated. Neither a match nor a difference counts as heard or verified.

### CUE-478
Without chosen ranges, `review.voice` MUST take one passage from each scene the voice speaks in, preferring marks and then transcript estimates. Scenes without a position are listed as skipped.

### CUE-479
`review.term` MUST find every use of the term in the script, in order, whatever a transcript says, with its scene, line, voice and context. Ranges in `at` replace estimates.

### CUE-480
Uses without a known position MUST be returned next to the playable ones and marked as untimed. If none can be played, the result still lists them all.

### CUE-481
Playing or measuring in a script MUST count only the audio decoded for that range. A ten-second clip near the end of an hour of audio works within the default limits. When the budget runs out, `LIMIT_EXCEEDED` names `cue check` or `cue render` if either can do the work. The total length of the clips that a script returns is limited too.

## Modified

## Removed

## Decisions

- Confirmed timing for a line belongs to one exact take. Authored script times and general listening reports never count as confirmed timing.

- An audition excerpt around a detected event or ending includes 350 ms on each side, clipped at the recording's boundaries.

- Estimate when a sound starts from the nearest attack candidate within 1,000 ms of its planned start, preferring the earlier one on a tie. Without evidence, report its position as unavailable.

- A scripted final pause is met if the take leaves at least half of the requested time, because generated performances don't time pauses exactly. Report both times.

- Never use a transcript as evidence of a final pause. Its segment times are estimates and often run past the last word.

- A final pause doesn't count if an ambience cue follows it, because an integrated recording includes ambience. A music cue after the pause doesn't matter.

- A transcript belongs to one performance take and the scene script that was current when it was added. Older transcripts stay readable after script edits or later transcripts.

- Voice comparison chooses the longest available line within its preferred timing source, taking the earlier scripted line on a tie. An explicit term range applies to each occurrence in the designated cue.

- Point marks can confirm a start for gap review. Comparison playback and final pause confirmation use marks with both a start and a later end.

## Notes

- Offline fail-first verification used `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_(46[89]|47[0-9]|48[01]|432_ReplacingOnlyWordsKeepsLinePlacementAnchor)' -count=1 -v` with provider credentials unset. The evals compiled, and all 14 IDs failed on the missing review and take operations, missing pause report, or missing cumulative audio limit. The ten-second late playback and the layered, damaged and nonterminal pause controls passed. The earlier placement anchor case still requires the queued `place-sounds` change.
- The existing Go facade exposes the public commands used by these evals. The implementation can add review operations, range accounting and built-in recipes under `packages/cue/internal/scripthost`, persisted timing evidence and pause inspection under `packages/cue/internal/project`, and pause playback guidance under `packages/cue/internal/command`. The audio inspection helpers under `packages/cue/internal/media` can support analysis and sample matching.
- The CUE-470 audit correction compares an existing placement and the approval and decision ledgers before and after `review.find`. The placement and decision subtests skip until `place-sounds` and `policy-and-decisions` expose their respective public operations. With provider credentials unset, `CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_470_FindRanksExactAndImperfectCopiesWithoutCommitting$' -count=1 -v` compiled and failed on the missing `review.find` operation, and both prerequisite skips were reported.
- Implementation passed offline focused evals for CUE-468 through CUE-481 and neighboring script help, recipes, authoring, recordings and listening evals. A separate CLI check staged a take, mark and transcript together, then verified that changing a mark or transcript after a later preview caused its apply to fail as stale.

## Provenance

- evals 2027-01-01T02:50:33.740227323Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=488 failing=30 passing=446
- audit 2027-01-01T02:51:10.120365725Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T02:54:36.039299085Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=490 failing=30 passing=446
- audit 2027-01-01T02:54:57.348069497Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T03:10:26.917697898Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=495 failing=0 passing=481

## Audit

No findings; checked CUE-468, CUE-469, CUE-470, CUE-471, CUE-472, CUE-473, CUE-474, CUE-475, CUE-476, CUE-477, CUE-478, CUE-479, CUE-480, CUE-481
