# A repair another director could finish

Two fresh directors worked on the same private *Tomorrow’s Weather* production in sequence. The first found the early knock unaided. The second chose a pause, applied it and checked the whole scene. Both wanted to keep the quieter reading of the handwriting line. Neither was certain that the hollow knock sounded like glass. This is an editorial timing result. Human approval remains open.

## First listen

I checked all 244 entries of the companion inventory and matched its manifest to the zip. I heard the raw preview before consulting the historical edit. I used the old listening and decision guides for context. No private fixture, historical code or ledger enters the build or evals.

At the PR #2 baseline, a fresh director received only the story, production brief, raw preview, executable, listening bridge and offline authority. No defect hints or command sequence. The director created a production and adapted the script through embedded help. The full WAV exceeded the bridge limit. Short review exports and overlapping checks worked. Four reports survived a nested restart on the original revision.

The director heard one page flip in place of a spoken page-turn sentence. They had scripted both. They heard the hush, then an impact before the final log entry and no knock afterward. They isolated a speech-free knock and decay in source frames [391200, 414000) at 24 kHz. I heard the same ordering. No known timing defect was missed. There was no hidden inventory of all possible artistic problems.

The director tried `scene --help` and `repair --help` and got SCENE_EXISTS and USAGE. The script was fixed and the recommendation could disappear behind a newer note. Both help forms now work, and an issue can pin the exact report. Script revision remains open. The page flip alone carries the action in the chosen performance.

## Intervention and handoff

I cited the fourth report, compared accepting the early knock with a retake and local editing, and wrote a bounded recipe. A discarded preview experiment extended a tail into a second copy of the knock. Checking the source samples exposed the error. I used quiet frames before the impact for the pauses and tail instead. This was coordinator work between trials. Neither director had to invent an editor outside Cue.

The final Weather recipe used only cuts on the supplied 470,832-frame mono preview. Its labels are end frames of the quiet segment. The three options add 50, 250 and 450 ms of quiet before the moved segment, plus the same 450 ms tail.

```python
for end in [385200, 390000, 394800]:
    option(end, take(0,391200), take(414000,470832), take(384000,end), take(391200,414000), take(384000,394800))
```

I stopped after proposing. A second agent started in a nested directory with Cue, listening access and the production. No preferred choice or defect was supplied in chat. The agent heard the whole raw take, shared transition, three endings and entire committed edit in sections. They found the shortest ending crowded the last word and the longest lost momentum. The middle pause let the knock answer the report. They heard one dry impact, no click or repeat. I also heard all three endings and the committed transition. There was no producer coaching or spending.

The director recorded a pass over [0, 975264) at 48 kHz, 20.318 seconds. The selected WAV digest is `f32c1486b38c7dae93bb4b2ba11e39294dda4beeb72204e6c7e01b47eb7d5246`. A cold render equaled the preview byte for byte. Independently decoded frames [710000, 940000) matched that slice. Comparing every other output frame to the original mono samples confirmed preservation of the speech, page and relocated knock. The stored raw WAV still matched the archive preview. Mono duplication does not create spatial detail.

The director reported that next still led with raw frame zero after verification. A follow-up changed next to lead with the active edit and point at the checked decision. Raw progress has its own cursor. I reopened both productions, checked the verdict and replayed a sibling using the comparison recovered from the selected ID. The fresh directors have not repeated the trial on those final guidance changes.

| Director-reported measure | Intake | Handoff |
| --- | ---: | ---: |
| Cue launches | 39 | 27 |
| Audio transfers | 11 | 14 |
| Audio seconds including repeats | 38.872 | 55.447 |
| Estimated returned text | 20 KB | 27.8 KB |
| Tool rounds | 18 orchestration calls | 10 rounds |
| Wall time | about 2 minutes | unknown, about 13 seconds of tool time |

Shell calls in intake numbered 27 including transfers. Handoff shell call count, exact model turns, input, cached input and output tokens, and exact filtered and unfiltered byte counts are unknown. One trial per role cannot establish efficiency gains. No provider calls, paid generation or charges occurred.

## Ferry control

I heard the raw signal, all three previews with lead and tail, and the selected edit. I also replayed the quiet join with a 100-fold monitoring gain. The middle option separated the third ping without an extra wait. I heard no obvious tick, balance shift or clipped ring. The low hum sounded continuous. These are listening judgments through a bridge. Calibrated headphone playback and independent human review remain open.

The [recipe](../examples/ferry.star) inserts room at [42000, 42000) on the original clock. These measurements use the left channel's first absolute sample over 1,000 after at least 2,400 frames below threshold. Crossings are five samples after the nominal attacks. This detector is specific to the fixture.

| Insert | Output frames | First crossing | Second | Third | Second interval |
| --- | ---: | ---: | ---: | ---: | ---: |
| Raw | 153601 | 19205 | 31205 | 43205 | 250 ms |
| 500 ms | 177601 | 19205 | 31205 | 67205 | 750 ms |
| 750 ms | 189601 | 19205 | 31205 | 79205 | 1,000 ms |
| 1,000 ms | 201601 | 19205 | 31205 | 91205 | 1,250 ms |

Both channels outside the insert matched the original exactly in all three renders. The room was identical across channels. Boundary steps measured +1 and +2 PCM counts per channel. The chosen map sends raw [0, 42000) to output [0, 42000), mono room [0, 18000) to [42000, 78000) and raw [42000, 153601) to [78000, 189601). The cold excerpt [41100, 79000) matched the full output across both joins. The original file remained byte-identical. Preview, frozen choice, live edit and direct edit all produced `f840bdf41154eadd372b68466be2169a164110e079ce30f21f54e473f87ef499`.

A competing ID returned STALE_PROJECT. An identical retry returned the original receipt. A separate direct run restored raw by undo and retrying the old key did not reinstall the edit. On a disposable control I changed policy after proposing. A favorable listening note still produced PRODUCER_REQUIRED. Another agent acting as a simulated producer heard the first 2.7 seconds of each choice and picked the middle. I recorded the simulated choice explicitly. This exercises a local report, with no human authentication or approval.

## Engineering evidence

Each row went through Fireweed evals, independent audit and implementation. The first audit requested stronger assertions for digest and revision, numbered citation guidance and oversized WAV recovery. Revised evals failed again before re-audit. The [archive](../changes/archive) contains the phase records.

| Change | Red evidence before implementation |
| --- | --- |
| 0013 · 035–037 | USAGE for issue, missing NO_ISSUE and NO_PROJECT on topic help |
| 0014 · 038–040 | USAGE on recipes, including the missing-issue case |
| 0015 · 041–043 | USAGE on proposal creation |
| 0016 · 044–047 | Missing policy and USAGE on selection and damaged inputs |
| 0017 · 048–049 | Missing verify_args and USAGE on verdict |
| 0018 · 050–051 | USAGE on direct application and stale revision |
| 0019 · 019, 023, 049 | Raw review stage and cursor displaced the active decision |
| 0020 · 052–053 | Missing active status, comparison and reversal link |
| 0021 · 040 | A late standalone past-end cut returned success and wrote output |

The executable and evals share cue.Run. The internal wave package owns sample mapping and rendering for previews, replays and live edits. Their common contract is observable through the same facade. A second Fireweed API would duplicate that contract today. Revisit extraction if another module actually needs independent audio operations. A single locked, snapshot-checked marker tracks this small production. Immutable media precede the atomic marker swap. A crash or failed disk write can leave unreferenced media or a stale lock. There is no garbage collector or power-loss recovery guarantee.

The two comparisons earned a small Go Starlark host. It accepts explicit trusted file or stdin input, loops, lists and three calls. It has no load, script I/O or ambient command execution. Caps include 8,192 source bytes, 20,000 interpreter steps, 32 MiB per input, six options, 16 clips and 60 seconds per output. It is not an isolation boundary for hostile code. Versions are pinned in go.mod with distribution notices in THIRD_PARTY_LICENSES.txt.

Only one current issue and one raw performance are supported. Each edit starts from raw. 24 kHz conversion uses linear interpolation. Cuts have no crossfades. Choose quiet joins and listen. A next experiment could compare a slight level trim on the isolated knock with the unchanged version while keeping the speech identical.
