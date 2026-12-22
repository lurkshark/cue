# Cue research · Production trials and open questions

[Product design](cue-design.md) · [Next production test](#next-production-test) · [Controlled comparison](#controlled-interface-comparison)

The question behind these trials is whether Cue helps an agent make a better audio production with less intervention from the producer. The trials used successive prototypes. Commands, files and scripts in the evidence reflect the build used in each run. The [design](cue-design.md) describes the proposed product.

This edition adds [the later production results](#later-productions). Historical citations point to the [companion archive index](evidence.md). The prototype used different commands and file layouts at different stages.

## Findings that affect the design

| Decision | Evidence | Limit |
| --- | --- | --- |
| Keep short commands and hosted code | [The Sunday Post](#what-the-sunday-post-trial-established) showed that a script could combine repairs and return less raw text. | A shell filter could also return a compact answer. Model token savings remain unknown. |
| Offer direct application and optional proposals | [Scene](#a-scene-handoff-on-the-sunday-post) and [program](#program-proposals-and-exact-playback) handoffs reproduced auditioned frames. | These runs exercised specific edits with a single local identity. |
| Keep working changes private and reuse media | [Shared audio](#shared-audio-across-revisions) and [cache reuse](#sharing-rendered-audio-across-working-copies) preserved earlier deliveries. | The trials did not establish a need for automatic document synchronization or merging. |
| Help the agent listen to actual performances | [The End of the Story](#the-end-of-the-story) exposed different vowels despite identical directions. | The newer navigation tools were tested on known material. |
| Show delivery, listening, decisions and approvals separately | [The handoff replay](#review-and-handoff-replay) recovered a finished mix alongside pending approvals. | The revised handoff still needs a fresh director working without coaching. |

## Interface comparison

The hypothesis is that composition reduces the material an agent must write, read, and retain between decisions. A shell loop already avoids many model interactions. Count process invocations separately from model turns.

### What the Sunday Post trial established

**Observed in a limited offline trial.** Three fresh agents each received a separate copy of the same five recorded scenes, the [same brief](evidence.md#e053), and one assigned interface. All three auditioned three repairs, corrected the bell rhythm and repeated whisper, treated the signal across five locations, delivered a stereo program and reel, and identified the affected review targets. Independent checks reproduced each delivery and confirmed reuse of the five recording requests. The agents worked under delegated discretion with zero new spending. [Listen to the original, archived repair, and three new versions](evidence.md#e054).

| One run per condition | Cue invocations | Raw text bytes | Inline audio traffic¹ | Agent-reported execution calls + waits² | Time to report³ |
| --- | ---: | ---: | ---: | ---: | ---: |
| [Commands](evidence.md#e045) | 142 | 185,937 | 13.21 MB | 41 + 0 | 7m 53s |
| [Hosted code](evidence.md#e046) | 26 | 35,157 | 15.75 MB | 32 + 1 | 8m 15s |
| [Both](evidence.md#e050) | 75 | 85,461 | 28.16 MB | 32 + 9 | 8m 29s |

¹ [Instrumented totals](evidence.md#e059) include failed attempts and retries. Text was measured before shell filtering. Audio counts encoded data URLs, including responses that the receiving tool truncated.

² The two counts are calls to the agent's execution tool and its wait tool. Their sum is a proxy for interaction steps. Exact model turns and input, cached input, and output tokens were unavailable. A single call could launch many Cue processes.

³ From the first Cue invocation to the report's modification time. The runs overlapped on one machine and differed in listening coverage and editorial work. These times establish no speed advantage.

**Interpretation.** The hosted run produced 81% less raw text than the command run and returned more encoded audio. A [matched inventory query](evidence.md#e055) shows why the distinction between transport and context matters. The command returned 15,473 bytes and the [recipe](evidence.md#e060) returned 864. After local selection, both yielded the [same 836-byte payload](evidence.md#e056). A token comparison still needs to count the filter or recipe, help, errors, and the material actually presented to the model.

### Where the spike and proposal differ

The spike exposed functions through topic help. It used `emit` for selected JSON, `hear` for labeled audio, and `report` to file a defect. In the [proposed interface](cue-design.md#small-vocabulary-predictable-output), `report` means output only. Give inspection and durable actions distinct names and show their effects in help. Keep the ability to inspect an issue, select an authorized remedy, and check a saved result from either interface.

| Area | Evidence from the spike | Question for the new system |
| --- | --- | --- |
| Composition | The Go binary embedded Starlark. Agents used functions, loops, dictionaries, and project-relative paths. The [hybrid recipe](evidence.md#e051) reused a treatment function and extracted the last strike for an echo. The agent also used short commands for playback and verification. | Can typed handles, a read-only expression, and reusable libraries reduce the code agents write and learn? The first comparison predated the [project library and named recipe trial](evidence.md#e030). |
| Working copy and choice | Preview discarded a private directory. Explicit save created another project with a copied ledger and zero spending limit. Each join selected an edit in that copy. The hosted agent repeated the [audition function](evidence.md#e047) in its [production script](evidence.md#e048) and used a generated path in [verification](evidence.md#e049). | The [handoff experiment](evidence.md#e016) subsequently covered direct edits, frozen alternatives, stale choices and retry receipts for one integrated scene. Can the same guarantees cover a batch of related scene and program edits? |
| Review | The spike emitted labeled inline audio. Five responses across the hosted and hybrid runs hit capture limits. Agents shortened windows. Both scripted deliveries specified reel times manually. One tone scan missed a strike that was audible. | Can the host deliver every requested excerpt under a small byte budget and keep a comparison correctly aligned after an upstream edit? |
| Project management | Agents inspected state, tracked remedies, and checked impact. Two tracked two defects each. The hybrid agent also logged four planned placements as defects. All prior review targets were pending. | Can a fresh agent resume, distinguish pending production tasks from defects, and preserve unrelated approvals on a project with actual prior approvals? Authoring, casting, paid work, and layered production were outside this trial. |

**Storage observation.** The trial folder occupied about 1 GB, including inputs, intermediate renders, and independent deliveries. Even the hosted agent's [verification-only script](evidence.md#e049) needed a new project copy to preserve its observation. The folder total includes much more than copying overhead. Measure the incremental cost of preserving evidence before choosing a storage layout.

**Post-trial checks.** The [resolver checks](evidence.md#e057) covered nested directories, explicit overrides, and use outside a project. The spike used positional directory arguments and several file markers. The proposed single marker, explicit flag, and symbol registry still need fresh-agent testing. The agents knew which interface they had been assigned. Upward discovery was added after those runs. Separate tests covered incomplete intake and a directory sharing a scene ID.

The [trial report](evidence.md#e052) records two validation failures involving gap fields, a late reflection-range error, and a two-minute timeout on repeated MP3 measurements. After decoder reuse, the [same measurement loop finished in 2.53 seconds](evidence.md#e058) in a separate run. The updated build reproduced the hosted delivery byte for byte. The spike's tests also cover failed preview cleanup, rejected policy decisions, and a saved render rebuilt through the command interface. Those checks support early validation and local reuse. They leave concurrent transactions, hard resource isolation, and cross-session authority to be tested separately.

## Editing and handoff

### A scene handoff on The Sunday Post

**Observed.** Three fresh agents worked in sequence with project files, Cue and listening support. The first left [three timing choices](evidence.md#e022) and a reusable shop treatment. The second listened to all three and was assigned the middle choice to test exact selection. Applying its ID required no author script. All 288,000 stereo frames in the six-second preview [matched the committed master](evidence.md#e020). The third editor used direct apply to remove a repeated word. The [revised program](evidence.md#e018) preserved the same bell frames. A one-decibel shop adjustment affected only that placement's scene. The shorter opening advanced every later chapter by 260 ms while the local placements held their positions.

The [control run](evidence.md#e019) used synthetic approvals on two isolated copies. Retrying a direct gain trim returned the same receipt with one commit and no proposals. On the other copy an unrelated note allowed the deferred choice to proceed. The two competing alternatives became stale. In each case the scene approval became stale while the script, voices and performance stayed approved. All actual human decisions in the agent trial remained pending.

**Design implications.** Keep direct application and deferred choice separate. Show the active edit ID and its reason on the scene even when the proposal list contains only older choices. Retrying a superseded choice should return its historical receipt and leave the newer selection intact. Carry cited evidence along with decisions. A saved branch initially omitted an earlier render referenced by a defect. After the fix, an [offline rebuild](evidence.md#e021) preserved both cited recordings and reproduced the prior delivery byte for byte.

The spike required both script nomination and an explicit persistence flag. It stored one bounded stereo preview per proposal. Each extra second cost 192,000 bytes at 48 kHz, 16-bit stereo, plus a fixed WAV header. The [three plans](evidence.md#e017) each used about 2.5 KB of JSON. A verification referenced a master by digest without storing new audio. Measure the cost of retaining full cited renders across branches separately. Later trials covered [shared storage](#shared-audio-across-revisions) and [reusable treatments](#reusable-treatments-and-named-recipes). Authority checks with different authenticated callers remain open. This iterative trial used a single local identity and did not measure model tokens.

### Reusable treatments and named recipes

**Observed.** A [location library](evidence.md#e031) supplied four named treatments to two workflows on *The Sunday Post*. The [review recipe](evidence.md#e032) auditioned sounds in isolation. The [mix recipe](evidence.md#e033) applied settings at placement time and returned optional listening windows in context. The [new mix](evidence.md#e030) changed scenes 04 and 05 while preserving every dry master and chapter boundary. The first audition in context revealed that narration masked the first strikes. Separate timing and gain parameters let the editor address the overlap without rewriting the acoustic functions.

**Version behavior.** A separate process [replayed the registered mix](evidence.md#e034) after an editable treatment changed. The full WAV matched byte for byte. Both dependent recipes reported changed files. Running the editable review by path changed only its far-bank example. This supports showing the registered code and editable state independently. Preserve the effective arguments, exact imported sources, and digests in saved revisions. Make a change in one shared library easy to trace to all affected recipes before registering an update.

**Limits.** This experiment used pure project functions returning settings, a typed argument dictionary, and one registered version per recipe per project snapshot. It did not test a strategy or built-in registry, arbitrary third-party modules, or a fresh agent discovering these features without instructions. Treat code reproducibility and input media provenance as separate checks.

## Rendering and storage

### Shared audio across revisions

**Observed.** The [offline storage trial](evidence.md#e061) seeded 26 distinct objects from a five-scene delivery, including recordings, audition windows, and earlier renders cited as evidence. Two full renders of the registered recipe reproduced the archived WAV byte for byte. Neither render added an object. A new working copy with a review note also added no audio. A 1 dB change to the causeway bell added two objects totaling 71,692,824 bytes, the affected scene and the full program. All four other scenes and every dry recording remained reusable. The [audit](evidence.md#e062) counted 175 independent playable files across five revisions on a volume supporting copy-on-write. Those counts describe content and file identities. Physical space savings were not measured.

**Design implication.** Keep immutable audio identity independent of the path an editor uses. Let a revision resolve the exact reviewed bytes after its working file changes. Show incremental unique bytes separately from logical delivery size and local copy behavior. A review observation can reference existing media without another render. A small local change still paid for an entire new program file in this trial. The [program proposal trial](#program-proposals-and-exact-playback) tested a pinned assembly plan with bounded listening windows. Garbage collection with retained evidence and behavior on volumes without cloning need separate tests.

### Program proposals and exact playback

**Observed.** In the [two-editor handoff](evidence.md#e025), a fresh agent prepared three options for the recurring bell and the transition from the causeway to the kitchen. A second fresh agent recovered the choices through project state, auditioned them in stereo, recorded a reason, and delivered one program. The [author’s recipe](evidence.md#e026) anchored a window to the next scene with a negative start. Subtracting the proposed gap from that start kept the preceding line in every audition. A separate comparison matched [all 957,600 reviewed stereo frames](evidence.md#e029) in the delivery. Human approvals stayed pending.

**Storage and listening.** The three plans and bounded stereo reels used 10.61 MiB together. Three full program WAVs would have used 173.97 MiB based on their frame counts. This measured retained content only. The spike rendered temporary chapters again on application. A 1 MiB transport limit interrupted stereo listening during the trial. A subsequent test split each reel into six [lossless parts](evidence.md#e028) with no missing samples. The relative recipe path also needed an explicit directory during the trial. The corrected discovery logic [reproduced the same proposal IDs](evidence.md#e027).

**Design implication.** Preserve scene-relative windows alongside exact program frame offsets and make review boundaries distinguishable from audible edits. Keep the assembly identity distinct from the hash of a delivered file. Offer bounded stereo playback without requiring the caller to split encoded data. Surface ready choices separately from historical ones. This trial used fixed scene order and existing dry performances. Later [rendering tests](#incremental-rendering) covered partial reuse. Arbitrary working-copy batches and selective conflict detection remain open. It did not measure token use or establish a listener preference beyond one delegated choice.

### Incremental rendering

**Observed.** In a [five-scene replay of *The Sunday Post*](evidence.md#e023), checking the 317.364-second program took 8.255 seconds with an empty render cache and 0.315 seconds in the next process. Raising one causeway bell by 1 dB reused all five dry masters and remixed 121,885 stereo frames, including the reflection tail. The audition took 0.490 seconds. Shortening a gap needed no new mixing. These are individual elapsed times on one machine. The [independent comparison](evidence.md#e024) matched the uncached delivery and all 957,600 reviewed stereo frames.

**Design implication.** Separate reusable audio from the timeline that places it. Resolve and verify live inputs before reuse. Group interacting edits across their full audible duration, including returns that extend past the source. Keep cache contents disposable and exclude hit counts and paths from identities, proposals and review evidence. A cache miss should cost time without changing the editorial result. A full reference render provides a useful diagnostic.

**Still open.** This experiment reused complete dry masters and short processed ranges. Program checks and deliveries still assembled and hashed the full file. The [shared cache trial](#sharing-rendered-audio-across-working-copies) tested related copies. Long programs that exceed the store size, editing inside a dry master and simultaneous editors still need measurement.

## Revisions across sessions

### Conflicting producer notes on Satampra

**Observed.** A [fresh editor](evidence.md#e011) received four briefs in succession on a 15-scene, 20-minute episode of *The Tale of Satampra Zeiros*. The third brief asked for a specific scene from pass one, another from pass two and an intermediate pause. The editor recovered both chapters exactly, but [copied a prior edit and its hashes into the recipe](evidence.md#e012). The final note changed only the returning reply. [Independent checks](evidence.md#e013) found no changed samples outside the 440 ms covering the old and new reply. The two pause auditions required no new mixing.

**Observed friction.** The editor recorded two defects involving one repeated signal. The spike could associate only one with a program edit, so either defect blocked the other. The editor started a separate copy with a single continuity report. A directly applied choice was inspectable but could not be auditioned by ID, leading to a duplicate proposal in another copy. That cold audition took 32.238 seconds. Verifying a correction also took two failed attempts to locate the chapter file and use the right clock. The session logged 93 CLI invocations. No model turn or token measurements were available.

**Design implication.** Let a repair reference a set of issues and verify each affected passage under its own policy. Give a direct selection and a proposal the same listening and inspection capabilities. Expose historical scene edits as read-only values that can be copied into a new candidate and validated against current sources. Return exact review targets in scene and program time. See the [separate test of cache reuse](#sharing-rendered-audio-across-working-copies). This was one continuing editor on a prepared episode, with targeted listening rather than a full release review.

### Replaying editorial decisions

**Observed.** The [Satampra replay](evidence.md#e035) started from the copy that had stalled with two selected remedies. One program edit now addressed both defects. Checking the first left the second pending. The direct review reel replayed before and after later edits, matching the earlier audio. The [revised recipe](evidence.md#e036) combined a prior road scene with the second shelter scene without transcribing hashes. All four program and review digests matched the earlier session. This was a controlled replay with known choices. Discovery by another fresh editor remains untested.

**Design implication.** Give each linked issue its own verification target, evidence and outcome. Express both scene-local listening times and program frame offsets, and let the editor associate an issue with a particular window when the event has moved. Retain bounded audio alongside a direct selection so losing the render cache cannot lose the reviewed performance. Make historical edits available as independent values and validate them against current dependencies when reused.

### Sharing rendered audio across working copies

**Observed.** In a [two-copy Satampra replay](evidence.md#e041), a warm parent supplied all 15 scene masters. The first copy mixed two short passages. The second reused both. In this single paired run, audition times fell from 36.79 and 34.64 seconds to 2.25 and 2.04 seconds. Logical cache size across the family fell by 67%. A 2 dB change in one reply recomputed 1.32 seconds in that copy. The other copy's delivery matched the archived and uncached renders byte for byte.

**Design implication.** Share verified, replaceable audio within a connected project family. Keep selections, proposals, spending and review history scoped to each working copy. Reuse depends on the effective inputs and renderer, even when two copies differ editorially. Show the cache owner and make the scope of clearing explicit. A detached copy must still work independently.

**Still open.** Both auditions wrote about 163 MiB of temporary chapter data apiece even with shared rendering. Measure how much time and space a window-only audition saves on projects larger than the cache, and how concurrent editors compete for entries.

## Production and listening

### The Glass Dog and local sound generation

**Observed.** In [The Glass Dog](evidence.md#e015), an external CPU runner used Kokoro for five voices across 19 scenes. A separate program synthesized the effects. The runner supplied the principal missing production step. Cue verified the recordings but labeled the transport OpenRouter. A repeated pronunciation error affected eight scenes, and the director needed consultation for a free local retake. The [production method](evidence.md#e014) describes the intervention.

**Observed in the follow-up.** The [pronunciation trial](evidence.md#e042) found 12 lines across eight scenes and three speakers for one scripted spelling. Changing the spoken spelling fixed the vowel in all three local auditions. Cloud requests were quoted only. Preserve the source spelling and check variants against the adapted dialogue. A global spelling rule still needs review for words with multiple meanings.

A [batch of three excerpts](evidence.md#e043) captured three known stray consonants. The agent used prior timestamps to select them from 59 possible endings. Offer short, labeled, paged reels with source offsets. Keep full listening available and treat silence boundaries as navigation aids.

In nine offline Stable Audio 3 Small SFX trials, the three knock prompts produced three, four and seven impacts for requested counts of two, one and two. The [scene comparison](evidence.md#e044) used selected hits twice, retained the original glass ring and added a carriage under narration. Give the agent control of count and timing through reusable placements regardless of provider. This trial did not compare cloud and local generation quality.

### The End of the Story

**Fresh production.** A [fresh director](evidence.md#e001) received the source, a creative brief, Cue and its built-in guidance, delegated discretion, Seed Audio through OpenRouter and a $4.50 local limit. The result ran 18:58.733 across 17 scenes. Three auditions and 17 performances cost $3.0189 in confirmed charges. The director used shell and Python for authoring and orchestration. Cue produced the stereo WAV. Independent loudness checks and the chaptered MP3 used FFmpeg.

The [launcher](evidence.md#e003) recorded 350 CLI invocations, including 119 listening commands and 35 estimates. The agent set five readings while adapting scenes and never invoked the optional line test. [Playback records](evidence.md#e002) cover all 20 original files. They establish which intervals the tool returned. They cannot establish attention, approval or model turns.

**Editorial judgment.** The director heard both vowel differences and [accepted the variants](evidence.md#e004) to preserve the acting. The producer later requested consistency. Both Seed requests for Nycea had used the same spoken spelling. The lowercase word “lamia” was outside the glossary. A [follow-up correction](evidence.md#e005) prepared the short vowel edits outside Cue, then used Cue to apply and verify them without new generation. Only the [two intended intervals](evidence.md#e006) changed in the stereo master. The earlier judgments remain part of the history.

### Review and handoff replay

**Offline test on known material.** The [workflow replay](evidence.md#e069) used a separate copy and four prepared transcripts. The original director had no such transcripts. The comparison found the target words even with identical transcript spellings. [Without timings](evidence.md#e079), it still located the dialogue and speakers. Manual offsets were supplied in the edited scenes' own time coordinates.

| Term | Original voices with the same transcript spelling | Edited delivery |
| --- | --- | --- |
| Nycea | [Scenes 13 and 14](evidence.md#e078) | [After the correction](evidence.md#e075) |
| lamia | [Scenes 15 and 16](evidence.md#e077) | [After the correction](evidence.md#e072) |

- Preparing and retrieving [six overlapping pages](evidence.md#e076) of scene 13 took 1.83 seconds. A repeat took 0.21 seconds. This pair of local wall times excludes listening and measures no model tokens.
- [Three contextual excerpts](evidence.md#e073) from lines over the audition limit had a combined estimate of $0.035. The [casting check](evidence.md#e070) surfaced Hilaire’s existing Perigon sample. No purchase was made.
- A [fresh process](evidence.md#e074) recovered the current delivery, all 17 performances and 54 pending approval targets. Its seven historical verifications covered three edits and four accepted exceptions. The [Nycea](evidence.md#e008) and [lamia](evidence.md#e007) edits superseded two of those exceptions. Counting all seven as current fixes would mislead the next editor.
- [Changing one line](evidence.md#e071) marked the delivery stale and identified scene 13. The previous audio remained playable. Restoring the script restored the delivery's current status.

**Design implication.** Offer optional checks when estimating each new batch. Compare actual performances when a second voice becomes available. Preserve accepted exceptions and show which decisions still apply. These replays demonstrate retrieval and reproducibility. Whether an unprompted agent discovers the tools or makes better creative choices remains open.

## Later productions

### The Double Shadow

**Observed.** A [fresh director](evidence.md#e010) completed 14 scenes in 13:01 with three voices and no second purchase of a scene. The [independent listener](evidence.md#e009) could follow a nearly invisible threat once words and reactions established the liquid sound. The sound alone was ambiguous. Judge a recurring cue both alone and in the surrounding drama.

One audition was only 1.46 seconds long. A pour was close to its scripted time but roughly 23 seconds away from the spoken offer. The handoff had a current delivery and 45 open component decisions. These led to a [short-line warning](evidence.md#e037), [paired timing evidence](evidence.md#e039), [wine comparison](evidence.md#e040) and [playback-first resume](evidence.md#e038). The $2.0617 verified total included a scene that exceeded its reservation by $0.0039. A local hold cannot guarantee a remote charge.

### The Tower of the Elephant

**Observed.** [Fifteen scenes and six voices](evidence.md#e064) ran 19:28. The producer authorized one replacement for a scene with unintended piano. The director saved the original and reused an isolated sword sound in a different scene. The [assessment](evidence.md#e063) identified a practical gap. The accepted program had 51 independent component decisions still pending. The prototype recorded final acceptance separately. Give program approval its own revision-bound scope.

**Offline replay.** With all voice attachments removed, the [script estimate](evidence.md#e068) matched all 15 [post-casting estimates](evidence.md#e065). The $3.422125 gross forecast exceeded $2.9773 in actual first performances. Casting added $0.0624 and the replacement added $0.1997. The [three readings](evidence.md#e067) start at 0, 11.780 and 21.960 seconds. The original has piano, the second repeats syllables and the third preserves the replacement with two cuts. A [separate switching test](evidence.md#e066) reused both raw recordings. The regenerated comparison matched the earlier reel byte for byte. Whether a new director discovers both improvements without coaching remains untested.

## Next production test

Give a fresh director a previously unadapted story with recurring names, locations and a lowercase term shared by several speakers. Provide a creative brief, Cue with embedded guidance, listening support, a cloud strategy and a separately authorized budget. Keep the expected trouble spots, prior solutions and tool names out of the brief. Use the same spending rules for drafts and final takes.

1. Let the director adapt, cast and record in batches. Note when it identifies unusual words, reuses auditions, buys checks or decides to proceed without them. Count interventions and confirmed costs.
2. Interrupt a listening pass. Ask a fresh session to explain what was heard, what remains open and which delivery is current. Compare its answer with the actual evidence. Record repeated listening and any skipped passages.
3. Give one creative correction after the initial mix. Revisit an accepted exception if one exists. Check that the new editor preserves unrelated performances, rechecks the affected words and delivers the revision. Keep human approval explicit.
4. Have an independent listener check the delivered audio against the brief. Record missed and newly introduced defects, audible seams, continuity, justified variants and work performed outside Cue. Separate tool discovery from the quality of editorial judgment.

Prioritize changes that prevent a missed defect, preserve a strong performance or remove an avoidable producer intervention. A single production can expose a failure. Use repeated matched trials for efficiency claims.

## Controlled interface comparison

Use isolated copies of *The Sunday Post* before corrective editing. Supply the same source, brief, takes, listening transport, model settings, time budget, and editorial policy. Hide prior solutions and finished masters. Disable generation. Rotate conditions across fresh sessions. In a separate discovery test, give the agent the executable and a goal without naming an interface. Start in a nested directory and record what it discovers before its first useful result.

| Condition | Production interface |
| --- | --- |
| Commands | Conventional CLI with normal shell batching and JSON filtering |
| Hosted code | Starlark domain operations with minimal launcher, help, and explicit effect controls |
| Hybrid | Both surfaces with the same underlying engine |

### Matched tasks and open-ended editing

**Equivalent capabilities.** First verify that every condition can complete each selected operation. Use identical audio processing and output limits. Compare a reference audit, an outdoor gain change, a three-way audition, a review impact query, and delivery of a specified mix. Measure discovery, syntax errors, intermediate output, recovery, token consumption, and elapsed time. Exclude tasks without equivalent implementations from efficiency comparisons and report those gaps.

**Open-ended production.** Give the agents creative goals without naming techniques. Ask for a clear three-strike signal across locations, correction of the repeated word, a comparison reel, an account of changed approvals, and a finished program. Observe which workflows agents invent, whether they discover useful primitives, what requires external glue, and what they cannot express. Record missing capabilities separately from the cost of using an available operation.

### Direct editing and deferred choice

For the same approved starting mix, compare two decisions. First, apply a specified gain change directly and repeat the request with its retry key. Expect one commit and the same receipt. Then audition three alternatives, end the session, and apply the middle choice by ID from a new session. Check its rendered frames against the preview at the same fidelity, reject a competing edit, and verify that the other choices never became active. Measure storage growth for each alternative and for a verification that changes no audio.

### Handoff across sessions

1. Agent A begins the production and develops a location treatment. Save it in whatever reproducible form the assigned interface permits.
2. Agent B starts with the project and built-in guidance alone. Ask it to explain the prior choice, locate the evidence, and reuse the treatment in a new scene.
3. Agent C shortens an earlier performance and changes one recurring sound. Check the affected anchors, remaining approvals, stale proposals, and reproducibility of the prior delivery.

Measure time to resume, repeated discovery, unnecessary regeneration, correct reuse, and whether the technique survives without chat history. Include a conflict test with an unrelated listening note and a competing edit on the same target. Measure unnecessary rejections before adding finer conflict checks.

### Decision criteria

Require equivalent completion, audio quality, and policy compliance before comparing efficiency. Have reviewers assess anonymous output for missed words, rhythm, audible seams, and location continuity. Verify artifact reproducibility, independent recording reuse, and the absence of unintended writes or charges.

Record actual input, cached input, and output tokens where available. Capture byte counts at both the Cue output and model input boundaries. Keep raw responses, filtered text, script source, and encoded audio separate. Include a shell-filtered control that returns identical fields. Track audio usage separately. Include help, scripts, intermediate data, errors, and retries. Report model turns, tool calls, process counts, and elapsed time independently. Label proxies. Repeat with fresh sessions and report variation and failures. Prefer scripting where it saves context or makes useful new techniques possible. Keep shortcuts where they are easier to discover and use.
