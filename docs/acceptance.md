# Acceptance exercises for the rebuild coordinator

These are black-box experiments. Choose tests for the held scope, write the actual Fireweed evals in their phase, and keep the answers out of blind director prompts. Separate measured facts, listening judgments and inferred causes.

## Starter queue

After the three queued changes land, run from the repo root in a clean shell.

```sh
set -eu
work=$(mktemp -d)
CGO_ENABLED=0 go build -o "$work/cue" .
"$work/cue" init "$work/play"
mkdir "$work/play/notes"
(cd "$work/play/notes" && "$work/cue" next)
"$work/cue" --project "$work/play" import source testdata/first-listen/story.txt --id story
(cd "$work/play/notes" && "$work/cue" show source:story && "$work/cue" next)
"$work/cue" probe testdata/first-listen/signal.wav
"$work/cue" probe testdata/first-listen/room.wav
```

Compare [fixture facts](../testdata/first-listen/manifest.json) with an independent reader. The stereo recording has an odd-length chunk with padding before the data, 153,601 frames at 48 kHz and a fractional final millisecond. It reports 3,201 ms. The mono recording is exactly 24,000 frames at 24 kHz. Also generate different legal files in evals. Truncate one, then change its declared length separately. Use a conflicting inner project and an explicit override. Check the unaffected outer revision on every failure path. Make sure no caller-side story edit changes imported bytes.

## First offline correction

Use [The last ferry](../testdata/first-listen/story.txt), the [brief](../testdata/first-listen/brief.md), [signal](../testdata/first-listen/signal.wav) and [room sound](../testdata/first-listen/room.wav). The WAVs were synthesized for this exercise. No actor or generated speech appears in them.

| Check | Independent expectation |
| --- | --- |
| Defect | The signal starts at 400, 650 and 900 ms. Both gaps are 250 ms. The second interval should be 1,000 ms. An onset detector may report a few samples later. |
| Alternatives | Insert 500, 750 and 1,000 ms of matching room sound before strike three. Use no crossfade for the arithmetic control. If using two fades of F frames, add 2F frames to the inserted material. |
| Timing | Keep the first two attacks fixed. The three third strikes now start at 1,400, 1,650 and 1,900 ms. The middle choice adds exactly 36,000 frames at 48 kHz for 189,601 total. |
| Listening | Hear all three with the lead-in and tail. Check the hum across the join, stereo balance and the final ring. Include the corresponding source and output ranges. The first two gaps alone do not prove the join is clean. |
| Handoff | Stop after proposing. In a fresh process recover the selected ID and evidence. Compare the rendered excerpt with the corresponding full-resolution frames. Reject a stale proposal. Retrying a successful ID returns the same receipt. Original bytes remain unchanged. |

Repeat with direct apply, an interrupted review, an invalid edit midway through a batch and a policy change between preview and commit. Preview and failure must leave no content revision or paid work. Put a second person in charge of a consultative decision. Confirm a favorable listening note cannot stand in for that decision.

## Spoken production checks

The optional reference archive contains these excerpts. A newly recorded or authorized imported scene can substitute. Require a listener for artistic claims.

| Production | Challenge | What to verify |
| --- | --- | --- |
| Tomorrow’s Weather | Someone knocks before the reveal. | Listen to the raw recording before consulting the edit. Move the isolated knock past “Visibility, zero.” Preserve the page turn and performance. Record verification against the revised timeline. |
| The Sunday Post | A bell is too regular and a whispered word repeats. | Hear three independent repairs, preserve the spoken performance, compare recurring placements, then check that only affected mixes and reviews change. |
| The End of the Story | Two speakers disagree despite matching text. | Find Nycea and lamia by cue, compare vowels, remove transcript timing, supply manual ranges, then recheck after edits. Treat spelling as a lead. |
| The Double Shadow | The wine pour lands near the scripted time but far from the offer. | Put the actual sound and its line on the same clock. Audition both in context. Test reference-duration warnings and delivery-first resume. |
| The Tower of the Elephant | Music under the first meeting, then doubled syllables on the replacement. | Hear original, replacement and corrected line with different start times. Preserve both raw readings. A finished-program approval leaves 51 individual component decisions unchanged in the historical case. |

## Reliability matrix

- Crash between durable reservation and response, between writing bytes and recording a receipt, and while awaiting billing. A second process cannot buy the same recording. Distinguish confirmed rejection from uncertain delivery. Uncertainty retains the hold. A verified overrun remains visible.
- Change an exterior bell gain, a line of dialogue, a spoken spelling, a listening sample and a generation attachment separately. Predict affected requests, masters, approvals and listening before committing. Compare to cold recomputation. A listening-only change cannot alter remote bytes.
- Submit a recipe that fails after staging one change. Try a path escape, unauthorized load, oversized media response and a long-running host operation. Check no partial writes, leaked attachment or permission escalation.
- Remove a file, truncate a cached preview and corrupt a manifest. Resume must identify the bad artifact and offer recovery without ordering a replacement. Verify stereo output, duration, chapter positions, clipping and the final sample with an independent decoder.

## Fresh director protocol

Keep the guided run separate from evals. Give a fresh director only the material, goal, Cue executable, audio bridge and explicit authority. A suitable offline brief is “Use these materials to make a faithful scene. Preserve the performances where possible. No purchases. Leave your work ready for someone else to continue.” Do not reveal expected defects or a command sequence. Introduce a conflicting note only after a first render. Hand off before the choice.

Log what was heard, missed issues, interventions, outside tools, pending decisions, rendered identity, charges, wall time and failure recovery. Separate model input and output tokens, turns, tool calls, CLI launches, returned text bytes and audio seconds. Mark unavailable counters unknown. Compare blinded listening judgments before attributing gains to the interface. See the [comparison protocol](cue-research.md#controlled-interface-comparison).
