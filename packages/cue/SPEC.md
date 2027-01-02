---
depends_on:
    - audio
    - mix
    - providers
    - requests
    - script
    - store
id_prefix: CUE
name: cue
---

# cue

## Specs

### CUE-001
`cue init PATH` MUST create the folder and its project marker, and return its `project` and `revision`. It refuses an existing project, or a folder that isn't empty, with `PROJECT_EXISTS` and changes nothing.

### CUE-002
A command MUST use the project named by `--project PATH`, or else the nearest marker at or above the caller's directory. `--project` names an exact root and never searches above it. Without a project, a command that needs one fails with `NO_PROJECT`, shows how to use `--project` and creates nothing.

### CUE-003
A marker that is corrupt, unreadable or a link, or a `.cue` directory that is a link, MUST fail with `INVALID_PROJECT`. Cue doesn't fall back to a project further up, and changes neither. A link to a valid project root works.

### CUE-018
`cue help` MUST work outside a project and in a broken one, and list exactly the commands that work in `usage`, one line each. `cue help NAME` and `cue NAME --help` return the same page. An unknown topic fails with `USAGE` and suggests the closest names.

### CUE-215
A command that finds the catalog in use MUST wait up to 20 seconds and succeed if it becomes free. After that it changes nothing and returns `CATALOG_BUSY` with a hint to retry. A damaged or inaccessible catalog MUST return a different code.

### CUE-224
A project whose format differs from the one this version writes MUST make every command that opens it fail with `PROJECT_FORMAT` and state both formats. That includes projects from earlier releases. No file changes, no provider is contacted and help still works.

### CUE-325
`cue --version` MUST print one JSON object with `product`, `version`, `build`, `os` and `arch`, and `commit` when the program has one recorded. It works outside a project, in a broken one and without a writable directory.

### CUE-326
These values MUST come only from the program itself. `build` is `release` for an unmodified stable release tag and `development` for anything else. Without a recorded version, `version` is `unknown`. The current directory, its Git repository and the network have no effect.

### CUE-382
In a new project, `cue next` MUST return the `project` and `revision` that `cue init` returned, and say that the project needs a story. It returns the same answer each time and changes nothing.

### CUE-383
A name that isn't a command MUST fail with `USAGE` and list the commands that work. A command from an earlier release gets the same answer as any other unknown name.

### CUE-384
`cue eval EXPR` MUST return one expression's value as JSON, together with `project` and `revision`. It MUST refuse anything that would stage an edit, report or play audio.

### CUE-385
`cue run` MUST accept a file, standard input or `-e CODE` with the same result. It returns `report` values in call order. A failure returns the line and the operation, and saves no change.

### CUE-386
A script MUST have no access to files, processes, the environment, credentials, the network or the database, except what the command line names. An attempt fails with an error that says so. Text in a project is never run as code.

### CUE-387
Scripts MUST have finite limits on source size, arguments, steps, result size, time and memory. Passing one returns `LIMIT_EXCEEDED` with the name of the limit and saves no change. `CUE_HOST_LIMITS` can lower each limit. `cue help limits` lists the current values.

### CUE-388
Reads in a script MUST see the edits it has already staged, while `project.base` stays as the run found it. Looping over a collection visits the members it had when the loop started.

### CUE-389
`cue apply CHANGE --reason TEXT` MUST commit exactly what the run previewed, in one transaction, and return a receipt with the actor, the reason and both revisions. It doesn't run the script again, so changing or deleting the script file after the run has no effect.

### CUE-390
Applying a change again MUST return its first receipt and commit nothing, even after later work, with another reason or from two processes at once.

### CUE-391
`project.candidate(label)` MUST save the working copy at that point as its own change. Edits made later in the script don't alter it. If the working copy at the end differs from the project and from every candidate, it is saved whole as one more change without a label.

### CUE-392
A run that stages edits MUST save them as a change with an `id`, and leave the project's content and revision as they were. If the staged edits leave the project the same as before, `changes` is empty.

### CUE-393
If anything the script read or changed has since changed, `cue apply` MUST fail with `STALE_CHANGE`, list it in `changed` and commit nothing. Reading a collection covers its membership and order. Other commits MUST NOT block the change. Heard reports, notes, spending and a new project revision never block it, even if the script read them.

### CUE-394
Applying one change MUST retire the others from the same run. Applying a retired, expired or unknown change fails with `CHANGE_RETIRED`, `CHANGE_EXPIRED` or `CHANGE_NOT_FOUND`, and a blank reason with `REASON_REQUIRED`. A change from another project counts as unknown.

### CUE-395
A script MUST have 15 seconds to finish by default. Time that Cue spends waiting for the catalog doesn't count.

### CUE-396
A change MUST stay usable for seven days, across restarts. `project.change(id)` returns its label, impact, needs, state and receipt, also after it was applied, retired or has expired.

### CUE-397
`cue run` MUST fail if the project as it is now can't accept the staged edits, with the same `error.code` and `error.subject` that applying them would give. A change that `cue run` saved can then be applied unless something changes or it lists `needs`.

### CUE-398
`project.changes` MUST list the project's saved changes, oldest first, with their label, state, needs and expiry, also in a new process.

### CUE-399
`cue help NAME` MUST describe every script operation with its signature, return type, units, effects, error codes and an example. The example runs as written or says what the project needs first. It works outside a project.

### CUE-400
A result too large to return MUST give its first part with `total`, `omitted` and `next`, the ID of the next page. `cue eval 'page("ID")'` returns the rest from the same revision. An expired page, or one from another project, fails and says to run the query again.

### CUE-401
A project object in a result MUST be encoded as its `ref`, `revision` and summary fields. A collection is a list of these. `fields` selects columns and returns `fields` and `rows`. Full scripts, prompts, digests and samples appear only when a script asks for that value.

### CUE-402
`cue help` with words that name no topic MUST return the topics and operations whose name or description contains them, best match first. If nothing matches, it fails with `USAGE` and suggests the closest names.

### CUE-403
An unknown method, argument or object ID in a script MUST fail with the line, the name and the closest valid names of the same kind.

### CUE-404
`cue help` MUST show one complete working script, the script namespaces and the workflow topics besides `usage`. It stays under 8 KB.

### CUE-405
`summary(fields=None)` MUST work on every project object, collection and impact, and return the same fields that `report` gives. Objects that later changes add follow the same rule.

### CUE-406
`project.add_source(id, text)` MUST store the exact text, including line endings and Unicode, and `project.source(id).text` returns it after the original file is gone. Text in a source is never run.

### CUE-407
Adding the same text under the same ID again MUST stage nothing. Different text under an existing ID fails with `SOURCE_EXISTS`, and an empty text or an invalid ID fails too. `project.sources` keeps the order in which sources were added.

### CUE-408
A recipe MUST declare its description and its arguments, each with a type, an optional default and an optional range. `cue help` shows these without running it. Adding a recipe with an invalid header fails with the field.

### CUE-409
Cue MUST check and convert the arguments of a recipe before it runs, and refuse one that is missing, unknown, repeated or out of range.

### CUE-410
A library MUST only define values and functions. It can load other libraries of the project. A cycle, an unknown library, an operation on the project while loading, or more than 16 libraries or 256 KiB fails.

### CUE-411
A named recipe MUST run the committed version with the committed libraries, and a change records which versions it used. Built-in names can't be replaced by a project. Adding a recipe or library under a name the project already uses replaces it for later runs.

### CUE-412
`--file NAME=PATH` MUST give the script that file as `files["NAME"]`, with the path taken from the caller's directory. No other file can be read. `args["NAME"]` holds each `--arg` value as text.

### CUE-413
A change MUST keep the bytes of the files that its edits use. Changing or deleting a file after the run doesn't affect `cue apply`.

### CUE-414
A missing or unreadable file MUST fail before the script starts. Reading `.text` from a file that isn't UTF-8, or `.json` from invalid JSON, fails with a different code for each and names the file. A repeated name fails with `USAGE`.

### CUE-415
`cue eval` and `cue run` with `--file` MUST work outside a project. There, using `project` fails with `NO_PROJECT`.

### CUE-416
A recipe and a library MUST declare the API version they were written for. One that this version of Cue doesn't support fails before it runs, and the error names both versions.

### CUE-417
`project.brief.update` MUST save the fields it is given and leave the others as they are. An unknown or blank field fails and names it. `project.brief.missing` lists the fields that have no answer, in the order in which `cue next` asks for them.

### CUE-418
`project.brief.text` MUST return the brief as Markdown made from the answers. `project.brief.replace(text)` keeps the given text instead, together with the structured answers. An empty text fails.

### CUE-419
`project.brief.history()` MUST list every committed version of the brief with its revision and text, oldest first.

### CUE-420
Cue MUST ship the four strategies and describe each with its layout, provider, cost basis, reference requirements, limitations and guidance. The requirements of an integrated strategy state how many speaking voices a scene can have.

### CUE-421
`project.add_strategy` MUST check the provider, model, supplier and placeholders of a definition before accepting it. Missing, repeated or unsupported placeholders, a mixed layout or an ID that exists with a different definition fail with the field at fault. Guidance in a definition is treated as text.

### CUE-422
A voice MUST need only a name and a direction. Character notes and a provider voice ID are optional and independent of each other. A narrator is an ordinary voice.

### CUE-423
Changing a voice MUST keep its ID and leave other voices as they are. An empty name or direction fails. Setting a field to the value it has stages nothing.

### CUE-424
`project.add_scene` MUST append a draft that cites an existing source, or put it after the scene named by `after`. Other scenes keep their order, recordings and edits. `project.scenes` lists active scenes in playback order, and there is no second order anywhere.

### CUE-425
A scene MUST be ready when it has a title, a source, a beat and at least one spoken line, and every line has a direction of its own or a voice with one. Otherwise it is a draft, and `scene.blockers` names each thing that is missing.

### CUE-426
Effects, ambience and music MUST have a description, and pauses a positive duration. Effects without a duration count as 1,000 ms, while ambience and music need one. Any of them may have a start time, and none becomes speech. An invalid value fails and names the cue.

### CUE-427
Retiring a scene MUST take it out of active work and keep its ID, script, recordings, history and place. Restoring puts it back there. Retiring twice, restoring an active scene or reusing a retired ID fails.

### CUE-428
The impact of a change MUST name the changed fields and the affected scenes, and nothing else. Each later kind of impact follows the same rule.

### CUE-429
One script MUST be able to add a source, voices and an ordered scene with dialogue, directions, sounds and pauses. A new process then reads back exactly those values.

### CUE-430
An unknown voice, a duplicate cue ID, an invalid duration or a cue that `before` or `after` doesn't find MUST fail the whole run and name the cue.

### CUE-431
`scene.script.text` MUST return the scene's cues in the script format, including staged edits. Passing it back to `set_script` stages nothing.

### CUE-432
`scene.set_script(text)` MUST replace the scene's cues. A cue whose ID stays keeps its identity, recordings and anchors when only its words change. A cue without an ID gets one that the scene has never used, not even for a cue that was removed since. `script.text` then shows it.

### CUE-433
An unknown voice, a malformed line, a duplicate ID or an invalid duration in a script text MUST fail with the line number and the offending text, and stage nothing. Every bad line is reported at once.

### CUE-434
`project.set_script(text)` MUST accept several scenes in one text. It adds the new ones in the order given and updates the others. Scenes that the text doesn't mention stay as they are. A new scene uses the project's only source. If there are several, it stays a draft until `set_source`.

### CUE-435
A saved change to one scene MUST stay applicable after another scene, voice or source is added or edited. A change whose script looped over `project.scenes` is refused with `STALE_CHANGE` after a scene is added or retired. Calling `project.impact()` doesn't count as reading the project.

### CUE-436
`project.source(id).set_text(text)` MUST stage a new revision of that source under the same ID and in the same collection position. The working source shows the new text immediately and the base keeps the committed text. Applying preserves the exact Unicode and line endings across restarts. Empty text fails, identical text stages nothing, and `add_source` with different text under an existing ID still fails with `SOURCE_EXISTS`.

### CUE-437
A scene MUST cite the source revision chosen when it was created or last given a source. After a source edit, `scene.source.revision` and `scene.source.text` still return the cited revision and its exact text, including after retirement, restoration and a restart. New scenes given the current source cite its latest revision. Calling `scene.set_source(project.source(id))` updates only that scene's citation and leaves its script unchanged.

### CUE-438
Applying a saved change that read or edited the current version of a source MUST fail with `STALE_CHANGE` and name that source if a newer revision has been committed. Reading only an earlier revision through a scene's pinned citation does not depend on the latest revision.

### CUE-439
`suggestions()` MUST list likely names and unusual terms from active scenes. `find(term)` returns every whole-word use of any phrase, in script order, with its scene, line, voice and the lines around it. It never matches part of a longer word. `also` adds aliases and other forms to the search, and each use says which form it is.

### CUE-440
A reading MUST change only the words sent to a model or shown as spoken, never the script. Readings match case, and the longest phrase wins where two overlap. A reading that would split an acting direction fails and names the line.

### CUE-441
A note MUST record that one voice says a term differently on purpose, with a reason. `find` marks that voice's uses with the note. A new note for the same term and voice replaces it, and the old one stays in the history.

### CUE-442
`find(term)` and the impact of a reading MUST list every other spelling of the term in active dialogue that differs only in case, with its number of uses and its reading, if any. Listing a spelling never changes it.

### CUE-443
Readings set in one script MUST be applied together. The impact shows each affected line as it is spoken before and after, once per line, however many readings touch it.

### CUE-444
`scene.add_take` MUST keep the file's exact bytes and format, so the take plays after the original file is gone. An added take is marked as imported and never gets a request, a receipt or a cost.

### CUE-445
The first take added for a job MUST become the selected one. A later take is kept next to it and changes nothing. A silent or damaged recording, a job the scene doesn't have, or an ID in use for other audio fails.

### CUE-446
`cue check scene:ID` MUST report for each job whether its selected take is missing, damaged or usable. It exits nonzero if any is missing or damaged, and never uses another take in its place.

### CUE-447
A take MUST keep the scene text it was recorded from in `take.script`. Passing that text to `set_script` and selecting the take brings back an earlier performance together with its words.

### CUE-448
`scene.select_take` MUST accept any take of the same scene and job, and keep all others. The impact shows whether the take was recorded from the scene's current text.

### CUE-449
Script times MUST be whole milliseconds, or exact frames through `frames(n)`, wherever a time is accepted. Clipping a clip gives the same frames as clipping the source once. An empty or invalid range fails and states the allowed range.

### CUE-450
`project.add_sound` MUST store exactly the given audio as a stereo sound with its origin, whether it comes from a file, a take or an edit. Silence fails. A later change to where it came from doesn't affect the sound.

### CUE-451
Saving an edit and applying any change MUST NOT decode audio, however long the project is. Both check that the stored files they refer to are present with their digests, and fail with `STALE_AUDIO_SOURCE` if one isn't.

### CUE-452
`files["NAME"].audio` MUST accept WAV and MP3, recognized by content. A damaged or unsupported file fails with its own code and names the file, before anything is staged.

### CUE-453
Adding a take or a sound MUST read its audio once to check it, without counting that toward the script's audio or time limits. An hour-long file can be added. Audio made from operations is written to a file by `cue run`, so applying the change decodes nothing.

### CUE-454
`cue listen` MUST return the requested half-open range as a WAV, with the ID, label, stage, actual interval and source. A range outside the audio fails. It works for a sound file outside a project.

### CUE-455
By default a page MUST be 16 kHz mono and at most 20 seconds, with `--stereo` at most 3.5 seconds at 48 kHz. Levels aren't changed. If a mono mix would cancel, the page uses the stronger channel and says so.

### CUE-456
The pages of a recording MUST cover every frame, including the last, with 2 seconds of overlap. Page numbers mean the same thing each time for the same audio. A damaged page file is made again from the original.

### CUE-457
A reel MUST play its clips in order with 180 ms between them, and return where each label starts and ends, both in the reel and in its source.

### CUE-458
`listen()` in a script MUST return only the audio it was given, with its ID, label, stage and range. `cue listen ID` in a new process plays the same samples, also for a change that was never applied.

### CUE-459
`review.compare` MUST return a labeled reel of the same passage before and after. With `match_levels=True` it evens out the levels, keeps the balance between channels and reports each gain.

### CUE-460
Joining the pages of a range in order, without their overlap, MUST give the same samples as converting the range once, except in a page that says it used the stronger channel. Each page makes that choice from its own audio alone.

### CUE-461
A returned file MUST stay available for at least one hour after Cue last returned it. Asking for the same audio again returns the same URL. Cue later deletes only files that it made for playback.

### CUE-462
Playback files MUST be readable only by the user, in the user's cache directory, or in a private temporary directory if that one can't be used. If neither works, `PLAYBACK_STORE_FAILED` recommends setting `XDG_CACHE_HOME`.

### CUE-463
Only `cue attest heard` MUST add a heard report. It stores the exact recording, range, stage and note, and labels them as reported by the agent. A report on a reel counts for each source range that the reel played. Playing, rendering or fetching audio never adds one. A blank note fails.

### CUE-464
Coverage MUST be the union of the heard ranges, so an overlap counts once. It tells unknown, partial and complete apart and gives the first range not heard. It belongs to one recording and stage, and never carries over to different audio.

### CUE-465
Withdrawing a report MUST remove only that report from coverage. A range that another report covers still counts. The report stays in the history with its reason, and the same range can be reported again.

### CUE-466
An unknown report MUST fail with `OBSERVATION_NOT_FOUND` and a blank reason with `REASON_REQUIRED`. Withdrawing twice returns the first reason. Neither a report nor its withdrawal changes a decision, an issue or the project's content.

### CUE-467
An audio ID MUST name exact audio and a range. It stays usable for seven days, or as long as a change, a decision, an issue or a heard report refers to it. An unknown or expired ID, or one from another project, fails and says how to get a new one.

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

### CUE-482
`scene.set_edit` MUST accept audio that is made from the scene's own selected take, sounds in the project and silence. Reads later in the script see its new length and impact. A value that was taken from `scene.edit.audio` before doesn't change.

### CUE-483
Applying an edit MUST store how it was made, keep the take unchanged and give a new process the same samples. If the take's file is missing or changed, the change can't be applied.

### CUE-484
Audio of an earlier edit MUST stay playable and unchanged after newer edits, also when a comparison, an issue or a decision refers to it.

### CUE-485
Setting an earlier edit again MUST make a new edit with the same audio, and leave the history as it was. `scene.edit.history()` gives each edit's revision, reason and whether it is current.

### CUE-486
An edit's audio MUST map each range to the source ranges it came from, including both sides of a crossfade, and mark inserted silence.

### CUE-487
`cue check scene:ID` MUST report an edit's length, peak, loud cuts and overloads, and exit nonzero when it overloads.

### CUE-488
Listening coverage of an edited scene MUST carry over to a later edit exactly where the audio is unchanged, including where it moved. New joins and changed audio need another listen.

### CUE-489
Selecting another take MUST leave an edit that was made from the old one unused, and list it in the impact. The scene then plays the new take until the edit is set again.

### CUE-490
`cue render scene:ID` MUST store the finished scene as audio and return its ID, length, digest and peak. The same scene gives the same render. A scene without a usable recording, or one that overloads, fails with the reason and stores nothing.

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
Listening coverage of a scene's mix MUST carry over to a later version exactly where the audio is unchanged, including where it moved. A changed level, sound or gap needs another listen only where it can be heard. A new join in the dialogue needs one too, even if the audio on both sides is unchanged. A report on a preview doesn't count for the applied scene.

### CUE-500
A gap MUST open at a quiet point of the dialogue and move everything later in the scene by its length, once. The dialogue is otherwise unchanged. A gap at a point that isn't quiet is reported with a quieter point nearby.

### CUE-501
`scene.place` MUST also accept `scene.track(cue)`. A placed track plays that cue's selected recording with its current edit, also after either changes, while placed audio never changes. Its position can also be a gap. If the recording is missing, the check fails and names the cue.

### CUE-502
Sounds placed with `at=gap` MUST play one after the other in the order they were placed, each `offset_ms` after the end of the one before. A gap without `ms` lasts until the last one ends plus `hold_ms`, so trimming a sound shortens it. A gap with `ms` has exactly that length, and sounds that don't fit fail. A sound's reflections can run on under the speech.

### CUE-503
With `until`, a sound MUST repeat and end exactly at the start of that line or gap, or at the scene's end, also after the point moves. Too little material for the crossfade, or an end before the start, fails.

### CUE-504
`duck_db` MUST lower only that sound while someone speaks in the scene's dialogue. The placement reports the intervals that it found.

### CUE-505
`cue render scene:ID --stems` MUST keep stems of equal length that add up exactly to `unscored`, and with music to `master`.

### CUE-506
`suggest_mix` MUST stage gaps and placements for every recorded cue, from marks, transcripts and quiet points. What it couldn't settle is returned as uncertain and stays unresolved. It never adds a mark or replaces a mix that exists.

### CUE-507
Changing one gap, offset or level MUST leave every other part of the mix as it was, except that later speech and what is anchored to it move once. A level never moves anything.

### CUE-508
In a layered scene, `scene.edit` MUST mean the dialogue performance. `scene.track(cue).edit` reads, sets and removes the edit of one sound recording in the same way and leaves the other recordings unchanged.

### CUE-509
The policy MUST be `delegated` until the producer chooses another. Only `cue attest decision policy MODE --reason TEXT` changes it. A new policy keeps all work and earlier decisions.

### CUE-510
An approval MUST cover exactly one target in its current version. A target that is incomplete, damaged, or waiting for something it depends on can't be approved, and the error names what is missing.

### CUE-511
A decision MUST keep its target, version, verdict, reason, time and whether the agent made it or reported it for the producer. A reported decision is never described as authenticated. A note leaves an earlier approval in force.

### CUE-512
When something an approval covered changes, that approval MUST become stale and stay in the history. Approvals of unaffected voices, scenes and recordings stay in force.

### CUE-513
`project.decide` MUST take one target and its own reason. It fails for a target that the same change edits. A script can't record a producer's decision, change the policy, or permit a purchase.

### CUE-514
Under the consultative policy, a change that edits a scene with a selected take MUST list the producer's choice in `needs`. That covers its script, edit, mix, placements, selected take and retirement, and the voices, readings and strategy it uses. Applying it without that choice fails with `RUN_AUTHORITY_REQUIRED`. `cue apply` uses the policy in force at that time.

### CUE-515
The producer's choice MUST be either `choose` on that change or `revise` on the scene, script or voice in question. A `revise` covers later edits to its target until one of them is applied. An agent's decision never counts.

### CUE-516
Under the consultative policy, these MUST need no choice: work on scenes without a selected take, new scenes, voices and sounds, the brief, the first take of a job, and restoring a scene.

### CUE-517
If an approval, a `revise` or a remedy for something that a change edits or decides was recorded after the run, `cue apply` MUST fail with `STALE_CHANGE` and name it. A note doesn't block it. Neither does a producer's `choose` on that change, or a producer's `revise` that gives the choice it needs.

### CUE-518
Under the delegated and autonomous policies, approvals by the agent MUST count for voices, scripts, takes and scenes, except for the version on which the producer last asked to `revise`. Approving that version fails with `APPROVAL_BLOCKED`. Under the consultative policy only the producer's count, and the agent can record just `note` and `revise`. A decision about a delivery is always the producer's.

### CUE-519
`scene.stale` MUST be true exactly when an earlier approval of the scene, its script, its takes or its voices no longer covers the current version.

### CUE-520
`cue attest decision` MUST accept `--revision REV`, the project revision that the producer reviewed. If the target or a decision about it has changed since, it fails with `STALE_DECISION` and records nothing. Commands that Cue suggests for a producer's decision include it. The result always names the version that the decision covers.

### CUE-521
An issue MUST keep the exact audio and range it was heard in, with what was expected and what was observed. That audio stays playable. A blank field, a range outside the audio, or an unknown remedy fails.

### CUE-522
An open issue MUST show its remedies with the recommendation, who may choose, and the script that records the choice. Reporting or replaying an issue never chooses a remedy.

### CUE-523
Under the delegated policy the agent MUST be able to choose a reversible local edit. A remedy marked as significant or as extra spending needs the producer. The consultative policy leaves every choice to the producer. The autonomous policy leaves none, apart from spending.

### CUE-524
A choice MUST name one offered remedy and a reason, and hold for the issue as it is now. New evidence or a new policy asks for a new choice. Choosing `regenerate` orders nothing.

### CUE-525
`issue.verify` MUST be about the committed result, with `start_ms` and `end_ms` on the clock of `scene.mix.render()`, over a range that contains the changed passage. For `accept` it is the audio and clock of the issue. Audio from a change that hasn't been applied, or from something else, fails. The issue gives the range to check on that clock.

### CUE-526
A pass MUST close the issue, and a fail opens the choice again. Both keep their evidence. A new issue can replace a closed one with `supersedes=`. Neither one approves anything.

### CUE-527
A change that alters audio under an open issue MUST name the issue and follow its chosen remedy, or it fails and lists the issues it touches. This covers every way of changing the sound, including moving it. `cue apply` MUST check this again, so an issue filed or reopened after the run also blocks the change. Changes elsewhere in the scene need nothing.

### CUE-528
A producer's choice on an issue MUST also cover the edit that carries it out, or for `regenerate`, selecting the new take and going back to the old one. An edit is covered where it changes audio within the issue's range or up to 250 ms on either side. Audio after it may move. Anything else that the change edits needs its own choice, even as part of the same operation.

### CUE-529
When audio under a closed issue changes, the issue MUST ask for a new check of the affected range. A change that leaves that audio as it was doesn't reopen it.

### CUE-530
`regenerate` MUST count as extra spending. `edit` and `accept` are local, unless the issue lists them in `significant`. A remedy has to be applied before the change that carries it out, so a change that does both fails and says to apply the choice first.

### CUE-531
`candidate.listen(start_ms, end_ms)` MUST play that range of the candidate's own mix, also after later edits in the script. The audio ID is in `previews` of that change, and the same frames of the applied scene are identical.

### CUE-532
The program MUST contain each active scene once, in the order of `project.scenes`, with its gaps. `add_scene(after=)` and `set_order` change that one order. Retiring a scene takes it out and keeps earlier programs playable. Restoring it puts it back in its place with its gap.

### CUE-533
`set_order`, `set_gap`, `overlap` and `place` MUST change only what they name. A gap and an overlap at the same join fail, and so do scenes that aren't neighbors, a missing or repeated scene, or an overlap longer than a scene.

### CUE-534
A sound placed after a scene MUST start at its offset from the end of that scene, and one placed before a scene at its offset from the scene's start. Offsets can be negative. Later changes to gaps, overlaps, order or length keep the offset.

### CUE-535
A sound that ends after the last scene MUST extend the program. A position before the program's start fails. When the scene that a sound is anchored to changes its audio, the timing is flagged as it is within a scene.

### CUE-536
A candidate MUST capture the whole program with its scenes, so that several arrangements can be compared and one applied. `listen` on a candidate from `project.candidate` plays its program, and on one from `scene.candidate` that scene's mix. The preview is the same audio as after applying.

### CUE-537
`program.history()` MUST list every committed arrangement with its reason and changed scenes, and `program.at(revision)` returns it with its audio.

### CUE-538
One scene's gap, overlaps and placements MUST be recoverable from an earlier arrangement with `program.restore(scene, revision)`, with everything else left as it is.

### CUE-539
Every placement of the sound MUST be found at its exact position, in the scene and in the program, with its treatment. This works on staged work and on an earlier arrangement.

### CUE-540
With `include_embedded=True`, places that only resemble the sound MUST be added in time order and marked as approximate with their score. A match inside a known placement or its tail isn't listed twice.

### CUE-541
Order, default gaps and absolute positions MUST be possible before every scene is recorded. An overlap with, or a placement anchored to, a scene without a recording fails and names the scene.

### CUE-542
Playing ten seconds of a program MUST decode only the scenes and sounds that are audible there, however long the program is, and equal the same ten seconds of the full render.

### CUE-543
A sound anchored to a retired scene MUST be listed as unresolved until it is moved or removed, and the program can't be rendered while there is one.

### CUE-544
Listening coverage MUST carry over between versions of the program by the same rule as in a scene, and between a scene and the program where the audio is identical.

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

### CUE-560
`cue export` MUST write a new file and return its path, format, digest and the project's revision. The brief comes out in the form that `project.brief.replace` accepts, a script in the form of `scene.set_script`, and a voice or a transcript as JSON. An existing path or one inside `.cue` fails, and no partial file is left.

### CUE-561
`project.publish` MUST accept only a stored, intact render of the current revision, and record its settings and digest. It fails while an issue in an active scene is open or a scene lacks a current approval, and lists them. Publishing the same render again stages nothing.

### CUE-562
A producer's decision about a delivery MUST be tied to that exact audio. It approves no scene, take or voice, and theirs don't approve it. A later program is a new delivery without a decision.

### CUE-563
`project.delivery_report(delivery)` MUST list each scene with its take and digest, open issues, ranges not heard and approvals. It is the same after a restart and changes nothing.

### CUE-564
The report MUST tell apart a damaged file, a missing scene, an old selection and a stale approval, and name each target. Intact audio is never described as approved.

### CUE-565
Exporting a take MUST write its exact original bytes, for any take the project has. If the stored file is missing or altered, it fails with `STALE_AUDIO_SOURCE` and writes nothing.

### CUE-566
Exported text of the brief or a script MUST name the revision it came from. Passing it back fails with `STALE_EXPORT` if that object has changed since. Text without a revision is accepted. The revision line is never part of the stored text.

### CUE-567
A voice MUST accept any number of listening samples in order. They never enter a request and never change one.

### CUE-568
A change that sets a generation reference MUST list the voice in `needs`. Applying it without `--permit-generation` for that voice fails with `GENERATION_PERMISSION_REQUIRED`. The permission covers exactly that recording and is kept with the reason.

### CUE-569
Clearing a reference MUST withdraw the permission at once and keep the recording for listening. Setting the same recording again needs a new permission. An earlier change can't bring an old permission back.

### CUE-570
A generation reference MUST be 2 to 30 seconds of sound that isn't silent, taken whole from its source, which can be an MP3. Shorter audio is never repeated to fill it. The original file and its digest are kept, and a source that has changed fails.

### CUE-571
`review.voice` MUST put the voice's listening samples first and then its selected performances, in scene order. Comparing never gives permission to send a sample to a provider.

### CUE-572
`voice.generation_ref.digest` MUST be the digest of the audio as it is sent to a provider. The original file is kept with its own digest.

### CUE-573
`production.compile` MUST return the same requests as an order for the same project would send, with the model-facing text and the digests of the references. Audio data is left out unless it is exported. Nothing is sent.

### CUE-574
The impact of a change MUST list the jobs whose request changes and those that stay reusable, and the approvals that become stale.

### CUE-575
A job with a reason that stops it, such as a missing reference or too many speaking voices, MUST be `blocked` with that reason and left out of the totals to buy. If its text is complete it still has an estimate. `forecast_micros` MUST add the estimates of all jobs, blocked or not, so that a directed script has a forecast before casting. If a job has none, the forecast is marked as incomplete.

### CUE-576
The plan MUST list each job once with `record`, `duplicate`, `kept`, `import`, `blocked` or `unpriced`. A request that an earlier scene already records is a `duplicate`. A job whose selected take was imported is `kept`, and a layered music cue without a take is `import`. Neither counts in the totals or makes them incomplete. Drafts are `blocked`, and retired scenes are left out.

### CUE-577
The totals MUST count only the jobs to `record`, with the estimate and a suggested reserve. The reserve is 50 percent higher for jobs priced by duration and exact otherwise. If a job has no price or a scene is blocked, the total is marked as incomplete.

### CUE-578
Jobs stopped for one reason MUST share one entry in `blockers`, with the scenes it affects.

### CUE-579
The plan MUST give the program's estimated length and its current length, which uses the recorded length of each scene that has one. A scene whose length is unknown is counted, so that a partial sum isn't taken for the whole.

### CUE-580
The recorded length MUST be the length the scene has in the program, with its edit and placed sounds.

### CUE-581
Changing the strategy MUST keep the script, voices and selected recordings, and list the recording jobs whose request changes in the impact. Changing only guidance affects no job. No provider is contacted.

### CUE-582
An order MUST freeze its requests with the model, the provider, the exact text and the references of each. Every part has an ID, `part:p_28`. Repeated requests are one part.

### CUE-583
A part MUST be sent only while it matches the committed project and its order hasn't expired. If a change makes one part out of date, the others can still be sent. A script that has staged edits which change a part returns an estimate without an ID, and says to apply the change first. An order expires after seven days.

### CUE-584
`cue budget` MUST show the limit, confirmed charges, holds, what is available and any overrun, in whole micros. The limit starts at zero. Setting it to zero stops new purchases and keeps every hold and charge.

### CUE-585
A grant MUST cover one order with its exact parts and references, up to the reserve, until it expires. It never sends anything, and scripts can't create one.

### CUE-586
A grant MUST be refused when the reserve is below the estimate, more than is available, or the order has expired or none of its unsent parts still match. The error says which. A part without a price needs `--unpriced MICROS`, the amount to hold for each such part.

### CUE-587
Withdrawing permission for a reference MUST stop every order that contains it, also after a grant and also if the same recording is permitted again. Other orders stay valid.

### CUE-588
`production.order` MUST work only in `cue run`, and `cue eval` refuses it. A run that fails leaves no order. Preparing an order takes no hold and changes nothing in the production.

### CUE-589
Each part MUST have its own hold. It is the part's suggested reserve, reduced toward its estimate by the same share for every part when the grant is smaller than the sum. A part without a price holds the amount given for it. When a part is sent, confirmed charges and open holds under the grant MUST NOT exceed its reserve. The order shows each part's hold.

### CUE-590
A new grant for the same order MUST replace the earlier one. It covers only the parts that were never sent, and its reserve is compared with their estimate alone. Holds and charges of parts already sent stay as they are. Without `--expires`, a grant lasts as long as its order. Switching to the consultative policy ends every open grant.

### CUE-591
Each part MUST be sent at most once, with exactly the frozen model input and only the permitted references. The request and its hold are stored before anything is sent. No key ever appears in output or in the project.

### CUE-592
A part MUST become `recorded` only when its complete audio is stored, decodes and isn't silent. It is judged by its bytes, whatever its content type says. The first recording of a scene's job is selected only if its request still matches the project. Otherwise it is kept as a take. An existing selection stays.

### CUE-593
Holds MUST be taken one at a time. If only one of two competing parts fits the budget, one is sent and the other is refused, also across processes.

### CUE-594
Running `cue submit` again MUST continue the order. It skips recorded parts and sends those for which no hold was ever stored. Storing the hold counts as sending. A part whose process stopped before an answer was stored becomes `uncertain` when the provider's time limit has passed, and MUST NOT be sent again. Until then it is `pending`. Two processes submitting one order send each part once.

### CUE-595
After a timeout, a lost connection or an unusable response, the part MUST be `uncertain`, keep its hold and never be sent again by this order. A charge of zero is never assumed.

### CUE-596
When a provider rejects a part, its state MUST be `failed` with the HTTP status and the provider's reason if it gave one, kept across restarts. The hold stays until the charge is settled. The other parts continue.

### CUE-597
An order with parts that failed or are still missing MUST make `cue submit` exit nonzero and list them, with every recording that arrived kept and usable.

### CUE-598
Before sending each part, `cue submit` MUST check the grant, the expiry of the grant and the order, the budget, the permission for each reference, the provider's key, and that the part still matches the project. If a check fails, the part isn't sent and takes no hold, and the result names it and the reason. Parts already sent are still collected.

### CUE-599
Just before sending a part, `cue submit` MUST look for the same request in every order of the project. If a verified recording exists, the part is `reused`. If another part with that request is pending, has an unsettled charge or waits for recovery, or its paid recording is damaged, the part isn't sent, takes no hold and names the other one. This check and storing the hold MUST be one transaction.

### CUE-600
A recording MUST match a request only if its receipt and its bytes both check out. Each job is reported as recorded, missing, out of date or damaged. An imported take is playable, and its match is unknown.

### CUE-601
Going back to an earlier text or direction MUST find the recording that was made from it. Changing a listening sample or an edit leaves every match alone. Changing a generation reference lists exactly the scenes in which that voice speaks.

### CUE-602
An audition MUST contain one spoken line with its direction and readings, and no reference, scene sound or other voice. It works for a voice without any scene. An empty line or one over 25 words fails, and fewer than 6 words gives a warning.

### CUE-603
A line test MUST use the voice's permitted reference. With `term`, it takes a phrase around that use, also from a line that is too long.

### CUE-604
`production.plan` MUST list terms that several voices speak, with the recordings that already contain them, and suggest a test only for voices without one. Tests are never part of the total.

### CUE-605
`voice.auditions` MUST list every audition of that voice, oldest first, with the exact text and direction sent, its state and its take. Later changes to the voice or the glossary don't alter the list.

### CUE-606
An audition MUST NOT change a scene, readiness or the program. Its hold and charge count in the budget.

### CUE-607
A job with a matching recording MUST be `reuse`, and one with an unsettled request `pending`. Neither adds to an estimate or is sent again, also when it comes from another scene and also when something would block a new request.

### CUE-608
`scene.selected_takes` MUST list the selected take of each job. `take.request` is the request a recording was made from, or `None` for an imported take. Its `voice_refs` maps each voice to the digest of the reference that was sent.

### CUE-609
A job whose paid recording is damaged or missing MUST be `blocked` and name the file to put back, and never be `record`. Only an order with `replace_damaged=True` buys it again, once, and `cue submit` lets that order through.

### CUE-610
While an issue's `regenerate` choice is open, a part that records that performance again MUST be sent only if the grant was given under that choice, the request differs from the earlier recording's, and no other retake for that choice is open or delivered. Under the delegated and consultative policies the choice MUST be the producer's. A choice that changed after the grant stops only that part.

### CUE-611
If a complete recording arrives and the catalog can't be written, its exact bytes and IDs MUST be kept with the part across restarts. `cue submit` fails and names the part. The next `cue sync` records it without a request or another hold.

### CUE-612
A kept recording whose bytes or IDs differ from what arrived MUST be refused and reported, with the hold unchanged. It can't be played or selected before it is recovered.

### CUE-613
If the work stopped between storing the audio and recording it, `cue sync` MUST check the request, the bytes and the IDs and then record the part. Repeating it changes nothing.

### CUE-614
A complete recording without a generation ID MUST be recovered as playable, with its charge unsettled. An ID is never invented.

### CUE-615
`cue sync` MUST look up the charge of every unsettled OpenRouter part by its generation ID, and accept it only if the ID matches. The amount is rounded up to a whole micro. A wrong ID, a malformed amount or no answer leaves the hold.

### CUE-616
One failed lookup MUST NOT stop the others. A settled charge is never looked up again. With `--wait`, only lookups that may still succeed are repeated until the time is over. `cue sync` never sends an order.

### CUE-617
`cue attest charge` MUST settle a part once with the given amount, including zero, and replace its hold. The same amount again changes nothing, and another amount fails. A settled part without a recording stays failed or uncertain.

### CUE-618
For a part whose charge can still be looked up, `cue attest charge` MUST be refused and point to `cue sync`, unless a completed lookup found no cost. A failed login or connection doesn't count as a lookup.

### CUE-619
The budget MUST show the same holds, charges and overrun in every command and in scripts. No error or interruption releases a hold.

### CUE-620
`cue sync` MUST read current prices for the project's models and report them next to the estimates that Cue uses, without changing those. It sends no project text or audio.

### CUE-621
A missing key, a rejected login, a redirect or a malformed response MUST give an error for that provider that contains no secret, and the rest of the sync still runs.

### CUE-622
After a failed or uncertain part is settled, a new order with a new grant MUST be able to send its request again, unless a recording was kept for that part. The old order never sends it.

### CUE-623
An outside charge MUST add to the confirmed charges and reduce what is available, without a hold, a grant or a take. Zero is valid.

### CUE-624
Each provider and generation ID MUST count once. The same amount again changes nothing, and another amount fails with `CHARGE_CONFLICT`.

### CUE-625
If the ID belongs to a part of one of the project's orders, the command MUST fail with `CHARGE_BELONGS_TO_PART` and name the part.

### CUE-626
If a part later turns out to have an ID that was reported as an outside charge, the part alone MUST count. The outside charge leaves the totals and the list, and the part is settled in the usual way.

### CUE-627
`project.delivery_report` MUST also list the confirmed charges and open holds of the recordings in the delivery. An open hold never makes intact audio fail.

### CUE-628
A part for fal MUST be queued once under the same grant, budget and reference checks. Its request ID is stored, and nothing is ever queued a second time for it.

### CUE-629
`cue sync` MUST leave a queued or running part `pending`, and fetch the result only when fal reports that it is complete. An unknown state or another request's ID is reported and changes nothing.

### CUE-630
A result MUST be downloaded only over HTTPS from `fal.media` or one of its subdomains, without a redirect and without sending the key. Its size is limited, and it is checked like any other recording. Its charge stays open until it is reported.

### CUE-631
If fal refuses the finished request with HTTP 400 or 422, the part MUST be `failed` with that status. Any other error leaves it `pending`, so that a later sync can collect it.

### CUE-632
`cue sync` MUST keep collecting a fal part after its charge is settled, until its recording arrives or fal refuses it. A recording that arrives then is kept as a take and never replaces a selection. If fal reported the part complete but gave no usable result, and its charge is settled, a new order with a new grant MUST be able to send the request again.

### CUE-633
If a provider accepted a queued request and the catalog couldn't store its ID, the ID MUST be kept and recovered in the same way, so the request is never sent again.

### CUE-634
A new project's next task MUST be to add a story, then the first missing answer in the brief, then the strategy with what each choice means for the production. Each comes with a script that saves the answer.

### CUE-635
From a story to a recorded scene, `cue next` MUST always give one task that moves the production on: write a scene, fill in what a draft lacks, cast a voice, or order or add a recording. Its script or command works once `fill` is filled in.

### CUE-636
When several tasks compete, `cue next` MUST choose in this order: recordings or charges in doubt, the check of the last applied change, a saved change that waits for something in `needs`, a choice or check that an issue waits for, a producer's `revise`, a flagged or unresolved edit, missing recordings, passages not heard, a render, and approvals. `open` counts what it passed over.

### CUE-637
`cue next` MUST show the latest playable delivery or render first, whatever else is open. If the project has changed since, it says so and names the changed scenes. If the file is damaged, it offers an earlier one or a new render.

### CUE-638
`cue next REF` MUST limit the answer to that scene, issue, voice, order or change. Retired scenes are skipped, but their unsettled charges aren't.

### CUE-639
The answer MUST stay under 8 KB in a project of any size. Lists are cut to the most urgent entries, and what was left out is counted with an expression that returns it.

### CUE-640
`project.status()` MUST return the same facts as `cue next` uses, for one object or for the project, and see edits that the script has staged. Production, listening, editorial state and approvals are never merged into one stage.

### CUE-641
`project.status()` MUST be small for a finished project and list what is open: scenes without a recording, unsettled parts, open issues, waiting changes, flagged edits and ranges not heard.

### CUE-642
When a new take arrives for an issue that chose `regenerate`, `cue next` MUST lead to a script that compares it with the earlier take. Either can be selected, and both are kept.

### CUE-643
After a change that alters sound is applied, `cue next` MUST lead to checking it, with the range to listen to, until that range was heard or the change was undone.

### CUE-644
`cue help adapt` MUST take a director from fidelity, length, voices, recurring sounds and pronunciation to a scene that works for the ear. It shows one visual action turned into sound.

### CUE-645
`cue help record` MUST explain what the project's strategy needs in a script: timing, effects, acting notes and what isn't allowed, with one correct and one corrected example. Help text never reaches a model.

### CUE-646
Each topic MUST name what comes before and after it and have at least one script or command that runs. Together they lead from a story to a delivery without any other source.

### CUE-647
Every example in help MUST run as printed on the synthetic project that the page describes, without a key, a grant or a network. An example that needs one of these says so next to it, and runs as printed once it is there.

### CUE-648
`cue help assemble` MUST have one script that repairs a join, changes a scene's level, places a sound twice, once across a scene change, adds a closing sound and sets delivery settings. It then shows the commands that apply, check, render and export.

### CUE-649
`cue help review` MUST say to report only what was played and heard, that a check, a render or an export isn't listening, and how to withdraw a wrong report.

### CUE-650
`cue help policy` MUST explain the four separate questions: who chooses a remedy, whether an edit can be applied, what may be spent and who accepted the result. It says what a script can never do.

### CUE-651
A copy MUST be a project of its own, with its own identity and every file it needs, that keeps working after the original is moved or deleted. Nothing done in one affects the other.

### CUE-652
A copy MUST keep the script, recordings with their receipts, edits, decisions, heard reports, issues with their audio, recipes and renders. If a file that these need is missing or damaged, the copy fails and names what uses it.

### CUE-653
A copy MUST NOT carry over the budget, grants, open orders, holds, charges, unapplied changes or any permission to send a voice's recording. If the original has unsettled parts, the result lists them as staying there, and it lists the voices that need a new permission. An existing path fails, and no partial copy is left.

### CUE-654
`cue storage` MUST report the project's total size and its parts, which add up to it, and the size of Cue's playback files next to it. A file with two names counts once, and one that disappears while it is measured doesn't make the command fail.

### CUE-655
Recordings, sounds, edits, renders, finished parts and the catalog MUST be separate parts. An unknown file counts as `other` and is never described as safe to delete.

### CUE-656
Without `--clear` or `--backup`, `cue storage` MUST NOT create, change or remove anything, follow a link, or read outside the project's data and Cue's own playback directory.

### CUE-657
`--verify` MUST check every stored recording, sound, reference, render and piece of evidence against its digest, including unselected takes and retired scenes. It works offline and in a moved project.

### CUE-658
Each problem MUST give the file's path, whether it is missing or damaged, and everything that uses it. One problem never hides another. The guidance says to put the original bytes back at that path.

### CUE-659
`--clear` MUST delete only finished parts that can be computed again and playback files that weren't returned in the last hour, and report how much it freed. A recording, a render, evidence or an open change is never deleted.

### CUE-660
A backup MUST be a complete project that opens with `--project` where it is, with its identity, budget, holds, charges, orders and recordings, checked against the digests while it is written. Its orders and grants can't send anything. Buying from a backup MUST need a new order and a new grant made there. An existing path fails. An interrupted backup leaves nothing that looks complete.

### CUE-661
`cue mcp` MUST complete initialization, list the three tools with their schemas and answer calls until its input closes. Stdout has only protocol messages. A failed call leaves the server ready for the next one.

### CUE-662
A result MUST be the text that the command prints, followed by one `audio/wav` item for each audio entry, in order, up to 10 MB in total. Entries beyond that keep their ID and say so.

### CUE-663
The server MUST NOT offer anything that commits, spends or reports. A `run` through it saves a change as the command does, and applying it needs `cue apply`.

### CUE-664
A failed command MUST return a tool error with the same JSON that the command prints. A tool's `project` argument selects the project, with the server's working directory as the default.

### CUE-665
`scene.reuse_take` MUST stage a local take with the original audio and verified request when that request matches the destination job. Reuse makes no provider call, order, hold or charge.

### CUE-666
Applying reuse MUST select the first take for an empty job and leave an existing selection alone. The source scene and the new scene keep independent selections, edits and approvals.

### CUE-667
Reuse MUST reject a missing or damaged source, an unverified recording or a mismatched request, name the take and job and leave the destination unchanged. A change to the destination request after preview makes the saved change stale. A missing or damaged recording at apply time gives `STALE_AUDIO_SOURCE`.

### CUE-668
For a missing selection with a verified reusable recording, `cue next` MUST offer a working script to use the matching take before requesting an external file. A pending request alone never counts as a recording.

### CUE-669
When a script reaches its time limit or its caller cancels it, its audio work MUST stop within a second. The run saves no change and returns no audio.

### CUE-670
Adding, restoring or moving a scene between two scenes that overlap MUST fail, name both and change nothing. `cue apply` checks this again, so that an overlap applied after the run also stops the change.

### CUE-671
`program.clear_join` MUST remove the gap or overlap stored for two scenes, whether or not they are neighbors or active now. If nothing is stored for them, it stages nothing.

### CUE-672
If its stdout or stderr is closed, `cue submit` MUST continue the order and store every recording and answer that arrives.

### CUE-673
After an interrupt, `cue submit` MUST send no further part and store the answer to every part already sent before it exits. A part that wasn't sent takes no hold. A second interrupt ends the command at once.

### CUE-674
Rendering again MUST replace a missing or damaged file of an earlier render when the new audio has the same digest. The earlier render then plays and exports again.

### CUE-675
Adding a file whose bytes belong to a stored recording that is missing or damaged MUST put them back and keep the existing recording with its selection, edits and decisions. The result names what was restored.

### CUE-676
A layered scene MUST report each effect, ambience or music cue that has a selected recording and isn't played in the scene. Placing its track, or audio made from its recording, resolves it, and so does removing the cue from the script.

### CUE-677
A scene MUST report each job whose script changed after its selected take was recorded, with the cues that differ. This applies to imported and generated takes. A current approval of that take settles it until the job's script changes again.

### CUE-678
While an active scene has an unplaced sound or an outdated recording, `cue check` of that scene or the program MUST list it and exit nonzero, and the scene can't be approved. `cue next` offers neither a render nor publishing for a target that contains it. `cue render` still works.

### CUE-679
For an unplaced sound, `cue next` MUST lead to a script that places it, which is `scene.suggest_mix` if the scene has no mix yet. For an outdated recording it leads to a new recording and says that approving the take keeps the old one.

### CUE-680
For a missing recording that the strategy can generate, `cue next` MUST lead to an order, then to the producer's grant, then to `cue submit`. It gives one step at a time, with the order, the estimate and the reserve. An order that still matches is continued, and never prepared twice.

### CUE-681
A step that sets the budget or grants an order MUST name the producer as the one who decides. Reading `cue next` never prepares, grants or sends anything.

### CUE-682
When the passage that an issue waits for has a heard report, `cue next` MUST lead to recording the result with `issue.verify`. When both takes of a retake were heard at that passage, it leads to selecting one of them with `issue=`. It never asks for the same listening again.

### CUE-683
When a scene's mix or the program exceeds full scale, `cue next` MUST lead to lowering it, with the position and the reduction that would fit, before any task that listens to, renders or approves that audio.

### CUE-684
A `revise` by the agent MUST appear in `cue next` as work on that target until the target changes or is approved. It ranks with the approvals, below a producer's `revise`.

### CUE-685
In a copy, an order or an audition that would send a voice's recording MUST fail with `GENERATION_PERMISSION_REQUIRED` and name the voice, until the producer permits that recording in the copy. A permission that the original gives or withdraws later never reaches the copy.

### CUE-686
A copy MUST keep each generation reference, and the recordings and approvals that depend on it stay current. Permitting the same recording in the copy changes none of them.

## Decisions

- document-exchange: Export requires an existing destination directory. Direct paths and the standard macOS `/tmp` and `/var` aliases are accepted.

- transcript-evidence: Segment ranges may meet at a boundary. Estimate cue timing by the positions of aligned words within each segment, and center omission playback on the surrounding transcript words.

- transcript-evidence: Rank estimated excerpts by mapped speech duration with a penalty for segments shared by different speakers and for authored overlap. Break score ties in cue order.

- term-reels: Estimate each occurrence from the transcript words aligned to that phrase's position, including substitutions. An occurrence with no usable aligned frames remains untimed.

- stage-performance: A raw issue can be ambiguous when the active edit contains multiple occurrences of its cited interval. If a proposed repair changes only one occurrence, ask which occurrence the issue refers to before applying the repair.

- verified-anchors: A point follows the first original frame at or after its time and must identify a frame before EOF. A line span can end at rounded-up EOF and includes the exact final frame.

- layered-dialogue: A gap on a confirmed line's start shifts that line, and a gap on its end follows the line. Tail silence follows the later of dry dialogue end and the final treated layer frame.

- spend-policy: A known-rate grant requires a reservation at least as large as the quoted estimate. The larger suggested hold remains advisory. The project must have a positive limit and enough available funds for the requested reservation when the grant is issued.

- settle-charges: OpenRouter billing accepts a JSON number or a string using JSON number syntax, including decimal exponent notation. Both the charge and the confirmed project total must fit in signed 64-bit micros.

- fal-terminal-states: If multiple attempts tied to the same regeneration choice deliver recordings, the first verified delivery remains linked to that choice. Each later delivery remains available as a separate take.

- loudness-report: Loudness is saved with the render and excluded from artifact and delivery identities, so measuring an existing master does not create a second delivery for it.

- start-over: @spec(CUE-018) Release packaging reads `usage` from `cue help` and looks for the line `cue init PATH`.

- start-over: @spec(CUE-224) New projects write marker format 2 and SQLite catalog format 7. Init creates the catalog before publishing the marker.

- run-and-apply: @spec(CUE-393) Cue records reads at the level of a project object, such as a scene or a voice, and of collection membership.

- run-and-apply: @spec(CUE-391) A run returns its changes in the order in which the script created them, with the unlabeled one last.

- run-and-apply: An edit that leaves the project's content the same keeps the current content revision.

- run-and-apply: Script source is capped at 1 MiB. A script has a budget of four million steps and is canceled after 15 seconds.

- run-and-apply: @spec(CUE-387) `CUE_HOST_LIMITS` is a JSON object with optional integer ceilings `program_bytes`, `argument_bytes`, `steps`, `result_bytes`, `time_ms` and `memory_bytes`. `cue help limits` returns effective ceilings under `limits`, and a failure names its ceiling in `error.limit`.

- run-and-apply: @spec(CUE-384) The expression result is `value`. @spec(CUE-389) The `receipt` contains `actor`, `reason`, `prior_revision` and `revision`.

- run-and-apply: @spec(CUE-393) A run reading `project.changes` depends on the saved collection's membership at the start of the run. The run's own saved changes count as part of that snapshot at apply time.

- run-and-apply: @spec(CUE-394) Omitting `--reason` is equivalent to giving a blank reason. @spec(CUE-396) The lifecycle states are `pending`, `applied`, `retired` and `expired`.

- run-and-apply: @spec(CUE-397) A blank or whitespace-only working title fails validation with `INVALID_TITLE` and subject `title`.

- run-and-apply: @spec(CUE-387) Arguments and encoded results each have a default ceiling of 1 MiB. Inline code and expressions use the program ceiling. A result includes its JSON envelope and terminating newline.

- run-and-apply: @spec(CUE-389) The receipt identifies the applying actor as `agent`. @spec(CUE-390) A repeated apply returns the original receipt with the project's current identity.

- run-and-apply: @spec(CUE-391) A candidate that matches the base can be chosen when the run also saved an edited alternative. Applying it records a receipt and retires the alternatives at the current content revision.

- run-and-apply: @spec(CUE-396) A pending change expires when the clock reaches `expires_at`. @spec(CUE-398) The listing uses catalog insertion order, with candidates from a run in script order.

- values-and-help: @spec(CUE-401) Times in results are milliseconds with names that end in `_ms`, and exact positions are frames with names that end in `_frame` or `_frames`.

- values-and-help: @spec(CUE-399) Operation help returns `signature`, `returns`, `units`, `effects`, `error_codes`, and a Starlark `example`. Examples that require setup identify it under `requires`.

- values-and-help: @spec(CUE-400) Paged lists use `items` and paged tables retain `fields` and `rows`. Continuations can be used across processes in the original project until 15 minutes after the query. A scalar that cannot fit within the result ceiling still fails with `LIMIT_EXCEEDED`.

- values-and-help: @spec(CUE-401) Saved changes expose `expires_at_ms` in the script summary. Keep the existing `expires_at` expiry in raw preview metadata and in the saved change collection for the CUE-398 contract.

- values-and-help: @spec(CUE-402) Search returns a `matches` list. A match in the name ranks ahead of a match only in the description, and search accepts words in one argument or across arguments.

- values-and-help: @spec(CUE-404) The overview returns `example`, `namespaces` and `topics` alongside command `usage`. The `workflow` topic teaches the preview and apply sequence, and `limits` describes script ceilings.

- values-and-help: @spec(CUE-400) A missing, foreign or expired continuation returns `PAGE_UNAVAILABLE`. Continuations are reusable until expiration and do not advance the content revision.

- values-and-help: @spec(CUE-402) A single command match that is missing only its final letter retains the CUE-018 unknown-help diagnostic. Search terms can match multiple words across a name and description.

- script-inputs: A named recipe run reads the recipe and its pinned libraries from the same snapshot as the project state it starts from.

- script-inputs: Imported libraries can total 256 KiB, counting each distinct file once, with up to 128 nested imports.

- script-inputs: `@builtin/import-story` imports `--file story=PATH` as a project source under the string ID supplied by `--arg id=ID`.

- script-inputs: Named input files share a default 16 MiB byte ceiling. A saved run retains the original bytes of each named file read through its text or JSON property.

- intake-and-strategy: @spec(CUE-420) OpenRouter Seed requests name the supplier `seed`.

- intake-and-strategy: Brief text is kept verbatim as UTF-8, including its line endings. Text with embedded NUL bytes is refused.

- intake-and-strategy: A strategy change must revalidate every active scene script. If one is incompatible, refuse the change and keep the earlier strategy and scripts.

- intake-and-strategy: A registered strategy version never changes. Registering an equivalent definition again has no effect, and a different definition needs a new version.

- intake-and-strategy: Cue doesn't store or enforce a target length. The brief can state one, and the producer decides whether a longer program is acceptable.

- intake-and-strategy: A new project has no selected strategy. After the story and brief answers are committed, `cue next` asks the producer to select one.

- intake-and-strategy: Updating structured answers keeps any replacement Markdown. The update still records a brief version when the answers change.

- write-scenes: In screenplay output, sound descriptions with no ending punctuation are displayed as sentences. Setting the generated screenplay back on the same cue preserves the original description, including its exact punctuation.

- glossary: Suggest glossary terms from capitalization, name particles, word length and Unicode spelling in active dialogue, including drafts. Exact lookup is case-sensitive and finds whole phrases by Unicode letters, numbers, marks, connectors and internal apostrophes.

- glossary: A glossary change affects only scenes whose spoken text changes. If no spoken text changes, no scene needs review or new recordings.

- glossary: A note about a different reading applies to one voice and one term.

- glossary: Suggestions and readings are lists of entries with a `term` field. A reading entry adds `reading`. A find result lists `matches`, each with its `form`, scene reference, cue ID, voice ID, canonical `text`, and the previous and next dialogue in the same scene as `before` and `after`.

- glossary: A find match carries the current `note` when there is one for its form and voice. The find result includes `note_history` with all versions for the searched terms, oldest first, and each note gives its term, voice ID, reading, and reason.

- glossary: A `case_variants` entry gives `term`, `count`, and the spelling's own `reading` when present. Find returns these entries in a list. Impact groups the lists by the exact term of each staged reading.

- glossary: Reading edits identify `reading` in `changed_fields`. Impact lists `spoken_changes` in playback and cue order, with the scene reference, cue ID, and spoken `before` and `after` text.

- glossary: A pronunciation note can be added for an existing voice before the term appears in dialogue. Adding a note stages a `pronunciation_note` field change.

- glossary: Reading impact shows each case variant's working reading, including variants updated in the same batch.

- takes-and-sounds: An integrated scene needs one recording of the complete performance. A layered scene needs a dialogue performance and one recording for each effect, ambience and music cue.

- takes-and-sounds: Adding a take again with the same ID, scene, job and original bytes returns the existing take. Its first source path remains its provenance.

- takes-and-sounds: A sound cue in a layered scene can't be named `performance`, because that ID belongs to the scene's dialogue recording.

- takes-and-sounds: A strategy change that removes a recording job keeps the take that was selected for it.

- takes-and-sounds: An imported performance belongs to the scene script in effect when it was first added.

- takes-and-sounds: Restoring a named performance also restores the scene script it was recorded from, so evidence and approvals tied to that script can apply again.

- takes-and-sounds: A layered sound cue still needs a recording when its strategy has no generation route for that kind of sound.

- takes-and-sounds: Exporting a take copies its original bytes without conversion.

- takes-and-sounds: `cue check scene:ID` returns `scene` and `jobs`. Each job includes `job`, `status` (`missing`, `damaged`, or `usable`) and its selected `take` ref when one exists.

- takes-and-sounds: Selection impact lists affected selections in `take_selections`. Each entry has `scene`, `job`, `take` and the boolean `script_matches`.

- takes-and-sounds: A take summary shows `origin`, `format` and `source_path`, and scripts can explicitly read `take.source_path`. A sound summary reports structured `origin` with `kind` (`file`, `take`, or `edit`), the file `path` or originating `take` ref when applicable.

- takes-and-sounds: Named audio read failures use `DAMAGED_AUDIO` for malformed recordings and `UNSUPPORTED_AUDIO` for unrecognized formats. The script's native decoded-frame ceiling is `audio_frames` in `CUE_HOST_LIMITS` and `cue help limits`.

- takes-and-sounds: Setting `CUE_AUDIO_STATS=1` adds an `audio_work` object to successful `run` and `apply` results. `decoded_frames` counts actual native source frames, including budget-exempt checks, and `validation_passes` counts full asset validation reads, including validation performed while writing an edited sound or take.

- takes-and-sounds: A take added without an explicit ID receives a generated ID scoped by scene and recording job.

- takes-and-sounds: The default script audio ceiling is 2,880,000 native frames. Opening an audio description and validating an asset for a take or sound are outside this ceiling.

- listen: A millisecond boundary selects the first source frame at or after that time, and an end rounded up past the end of the file selects the last frame boundary. Durations in milliseconds round up.

- listen: Stereo playback uses 48 kHz PCM16 and duplicates mono into both channels.

- listen: A handle identifies exact audio bytes. If a loose source file has changed since the handle was issued, refuse playback instead of playing different audio.

- listen: Preview level matching applies one gain to each excerpt so that its louder channel's sample peak reaches −6 dBFS. A silent excerpt gets no gain.

- listen: Listening reports, approvals, spending and pronunciation exceptions don't change the project's content revision.

- listen: Listening coverage of a recording is unknown without a report, and otherwise partial or complete. Measure it in frames of the recording that was heard.

- listen: A listening report can be withdrawn even if its audio is missing or altered, because withdrawing removes a claim and doesn't make one.

- listen: Accept a listening report for a whole take. Cue can't tell what the listener heard, and a short take is often heard in one go.

- listen: For a compact page, use the stronger channel when the peak of the average is at most one tenth of either channel's strongest peak. Measure only the selected page.

- listen: Split an audio ID's range into shorter pages when fetching it in stereo would otherwise exceed the playback page limit. A script preview of a longer clip returns its first page and a continuation.

- find-passages: Confirmed timing for a line belongs to one exact take. Authored script times and general listening reports never count as confirmed timing.

- find-passages: An audition excerpt around a detected event or ending includes 350 ms on each side, clipped at the recording's boundaries.

- find-passages: Estimate when a sound starts from the nearest attack candidate within 1,000 ms of its planned start, preferring the earlier one on a tie. Without evidence, report its position as unavailable.

- find-passages: A scripted final pause is met if the take leaves at least half of the requested time, because generated performances don't time pauses exactly. Report both times.

- find-passages: Never use a transcript as evidence of a final pause. Its segment times are estimates and often run past the last word.

- find-passages: A final pause doesn't count if an ambience cue follows it, because an integrated recording includes ambience. A music cue after the pause doesn't matter.

- find-passages: A transcript belongs to one performance take and the scene script that was current when it was added. Older transcripts stay readable after script edits or later transcripts.

- find-passages: Voice comparison chooses the longest available line within its preferred timing source, taking the earlier scripted line on a tie. An explicit term range applies to each occurrence in the designated cue.

- find-passages: Point marks can confirm a start for gap review. Comparison playback and final pause confirmation use marks with both a start and a later end.

- edit-performances: When edited audio splits, shortens or repeats a line's source range, keep it as one occurrence and report each surviving part on the edited audio's clock.

- edit-performances: In edited or assembled audio, use a confirmed line's mapped position only if the whole line survives. A partly removed line needs new offsets.

- edit-performances: A staged performance edit lists `edit` in `project.impact().changed_fields` and the scene in `affected_scenes`. When a take selection leaves an edit unused, `unused_edits` lists its `scene` and `revision`.

- edit-performances: `scene.edit.audio.time_map.spans` uses half-open result and source frame ranges. Source spans identify their take or sound in `source`, overlap spans give both contributors, and a `gap` span marks inserted silence.

- edit-performances: An occurrence returned by `review.term` lists its surviving ranges in `parts`, in edited order and with `start_ms` and `end_ms` on the edit's clock.

- edit-performances: `cue check` reports edit `frames`, `duration_ms`, `peak`, `overloads` and `warnings` beside the existing recording-job results. Warnings identify a cut by `cut_frame`. A new crossfade needs listening across its whole overlap, including its endpoints.

- edit-performances: `@builtin/review-joins` returns one labeled excerpt per join in edit order. A scene edit with no joins produces no excerpts.

- edit-performances: `cue render` returns `ref`, `digest`, `frames`, `duration_ms` and `peak`. `cue listen` accepts the returned `render:` reference after later edits and across process restarts.

- place-sounds: Check a scene mix for overload after summing the performance and all placements.

- place-sounds: Any net change to a placement's settings requires a new review of the mix, even if the resulting audio is identical. A scene approval covers the exact committed mix.

- place-sounds: Apply a placement's offset after mapping its verified source position onto the output clock.

- place-sounds: A placement keeps the confirmed range and exact take it was anchored to. Confirming new timing for that line or marker never moves existing placements silently.

- place-sounds: A placement offset can be negative if the resolved sound still fits within the scene timeline.

- place-sounds: A placement that replaces dialogue silences it from the placement's resolved start, for a span that fits within both the trimmed direct sound and the remaining dry scene. Warn that dialogue underneath can be affected.

- layered-scenes: A layer must start between the beginning of the chapter and the end of its dry dialogue, inclusive. It may play past that end.

- layered-scenes: A layer inserted in a gap is offset from the gap's start or the preceding layer's direct end. The gap's final hold follows the last direct end.

- layered-scenes: Gap cuts strictly increase on the performance's clock and never cut through a confirmed line, even with a fade. An inserted gap or unfaded interior cut must fall where both channels are quiet, about −50 dBFS.

- layered-scenes: Detect speech for ducking in the finished dry dialogue, using windows aligned to the start of the chapter. Keep detected speech separate from confirmed line times.

- layered-scenes: Suggest a cut for an effect only at a single quiet interval between its neighboring lines, within 750 ms of the preceding line's end. Without a unique cut, stage the effect as unresolved.

- layered-scenes: Suggested ambience starts at chapter zero and loops to dry dialogue end. Suggested music plays once from an existing point mark or from chapter zero.

- layered-scenes: A loop placed inside a gap requires a fixed gap length because a later loop endpoint would also move with an automatic gap.

- policy-and-decisions: A scene can be approved only when its script, the voices it uses and its required selected takes are approved and every required recording is usable.

- policy-and-decisions: Check a scene's upstream approvals when its approval commits. Later upstream decisions leave the scene approval valid while the scene's own inputs stay the same.

- policy-and-decisions: A take approval covers the original recording and the script inputs for its job. The approval of a layered sound follows its own cue, so dialogue changes don't affect it.

- policy-and-decisions: A voice approval covers its card, listening samples and latest generation permission. Changing the samples can make voice and scene approvals stale but preserves take approvals.

- policy-and-decisions: Under consultative policy, a change with no net content edits can be applied without a producer's choice.

- policy-and-decisions: Check the current cast and selected recordings inside the write transaction. A note never changes the last verdict, and a choice to retake applies only to the script and take it was made for.

- policy-and-decisions: Report the effective editorial mode in the top-level `policy` field of the existing `cue next` response, as specified in `changes/0191-next.md` and illustrated in `cue-design.md`. This makes the initial mode and subsequent policy transitions directly observable for CUE-509.

- policy-and-decisions: A reviewed content revision is the beginning of the review window for an explicit `--revision` guard. A decision on the same target recorded against that revision invalidates the guard, including when both reports arrive concurrently.

- issues: An issue can cite any retained recording of its scene, even when another take is selected.

- issues: The remedies for an issue are edit, regenerate and accept. Compare them on quality, continuity, performance risk and cost.

- issues: Filing an identical issue again returns the saved issue. A different report needs a new ID.

- issues: Changing the editorial policy clears an issue's active remedy choice, even if the policy later returns to its earlier mode. History keeps the superseded choice.

- issues: Resume the earliest open issue in an active scene, then the earliest chosen remedy awaiting follow-up. If the cited audio is missing or altered, ask for the exact bytes or a new report.

- issues: A resolved issue can have one direct successor. A further correction can replace that successor only after it passes verification.

- issues: After a replacement recording arrives, the producer can still keep the earlier take. That decision replaces the choice to regenerate and has its own reason and recheck.

- issues: The script approval-status list omits the version for pending entries. Recorded decisions and actual approvals keep their versions.

- program: There is no gap before the first chapter unless one is set. A gap set for a chapter, including zero, replaces the default gap.

- program: A transition overlaps two adjacent chapters with an equal-power stereo crossfade. It replaces the default gap and conflicts with a positive gap set at the same boundary.

- program: An exported chapter is a slice of the mastered program, so it includes transitions, program placements and mastering.

- program: `program.scene(id)` exposes `start_ms` and `end_ms` on the program clock. `program.at(revision)` accepts the commit revision from `program.history()` and uses the same `render()` method as the current arrangement.

- program: An occurrence's `at_ms` is on the program clock and `scene_ms` is on the attributed scene's clock. Exact matches have method `placement` and expose the placement settings in `treatment`. Embedded matches have `approximate=True` and a numeric `score`.

- program: Program listening coverage appears in `program.listening` and `project.status()` at stage `program`, using the same fields as scene listening coverage.

- program: A program placement with `until="end"` repeats to the end of the chapter timeline before program placement tails. Program ducking uses the assembled dialogue with chapter gaps and crossfades.

- check-and-render: A saved render stays playable and exportable after its inputs change, and is marked stale.

- check-and-render: Missing or altered audio fails a program check, which still reports everything it found. Stale approvals and billing holds never make intact audio fail.

- check-and-render: A render records the takes used in each chapter, so a later change of selection can be traced.

- check-and-render: A lost or altered take that the program doesn't use has no effect on whether a delivery is sound.

- check-and-render: Storing a program keeps its chapters in render storage even when the bytes match an original. A missing original leaves the saved chapter playable.

- check-and-render: Calling `program.set_delivery()` clears the settings. Fixed gain defaults to unity with a full-scale sample peak ceiling. A loudness target with no specified true peak uses -1 dBTP.

- long-renders: Identify a finished audio part by its inputs and the renderer version, and verify its bytes before reuse.

- long-renders: Ordinary progress starts after one second and continues at least every four seconds while work is active. `CUE_AUDIO_STATS=1` starts progress immediately and includes completed parts on short commands.

- long-renders: A cold check reopens the retained render's historical sources and bypasses all disk caches. Within the same invocation, identical sections can share audio independently computed from those originals.

- deliver: Publishing equal settings for the same revision reuses the existing delivery. Deliveries with different peak ceilings stay distinct even when their bytes match.

- deliver: An unresolved issue in an active scene or a missing current scene approval blocks publication.

- deliver: A publication preview is applied separately from content edits so the published render still describes the committed revision when publication takes effect.

- deliver: Delivery listening coverage uses attested windows on the exact retained master or its exact chapter artifacts. Chapter ranges are relative to the start of each chapter.

- voice-references: Permission to send a voice clip to a provider can be withdrawn. History keeps the withdrawal and its reason, and using the clip again needs new permission.

- voice-references: A request that uses a voice clip needs current permission for it and an intact, nonsilent file that matches its recorded digest.

- voice-references: Using a voice clip for generation needs explicit permission for that voice and that exact take. A listening-only clip needs no permission.

- voice-references: A withdrawal adds the original to listening samples if that recording is not already there. Repeated explicit sample entries keep their separate labels and positions.

- voice-references: The consultative policy still governs edits to recorded scenes' voices. A withdrawal can take effect without a producer's editorial choice.

- plan-recordings: An estimate with unpriced jobs has a known subtotal and no total. Priced jobs still count when another job in the scene is blocked.

- plan-recordings: A script forecast excludes casting, tests and retakes, and labels its rates as offline and historical.

- plan-recordings: A scene's length comes from its current take, edit and placements, as in the program, and never from an older saved mix.

- plan-recordings: An estimate checks the number of voices. The length and size of a fal voice clip are checked before submission, and a failure sends no request and takes no hold.

- plan-recordings: An explicit scene selection plans the selected scenes in program order. Export looks up a digest against committed, active scenes and uses the current permissions.

- orders-and-grants: A job can't be ordered if its estimate or suggested reservation doesn't fit the integer micros range.

- orders-and-grants: An order's total counts only new work. Reused recordings and duplicates may show their price but add nothing.

- orders-and-grants: Requests with the same digest are bought once.

- orders-and-grants: The expiry of an order stops new submissions only. Its frozen requests can still be inspected.

- orders-and-grants: Available funds are the limit minus confirmed charges and outstanding holds, and never below zero. An overrun is the part of a job's confirmed charge that exceeds its hold.

- orders-and-grants: A grant freezes the exact requests, provider, attachments and the permission revision of each attachment. It is no longer valid from the moment of its deadline.

- orders-and-grants: Buying a request that has no usable price requires explicit acknowledgment and a positive reservation.

- orders-and-grants: A Go host can supply historical rate availability by provider and model through `cue.RunWithRates`. A nil callback uses built-in rates. An order freezes this availability when prepared, while range checks and spending controls still apply.

- orders-and-grants: Block new orders while a provider cost is unsettled and has no hold.

- orders-and-grants: Warn about an outdated supplier but don't block the order. Cue can't check offline whether the provider would accept it.

- orders-and-grants: The first occurrence of a request digest supplies the part's scene, job, and references. The part keeps that identity when the order is inspected later.

- orders-and-grants: Round each proportional hold down to whole micros. Any remainder stays unallocated within the grant.

- submit-orders: A grant pays for each request once. A failed or uncertain part keeps its hold until it is settled and is never sent again under the same order.

- submit-orders: Repeating a submission after its deadline can return the retained jobs, including failed ones, but never starts a new purchase.

- submit-orders: An HTTP 4xx or 5xx response records a failed attempt and leaves its hold in place until the charge is reconciled.

- submit-orders: A queued part, or one with evidence of a delivered recording, still blocks buying the same request again after its charge is settled. The exception is a fal part that was reported complete without a usable result.

- submit-orders: Report a provider's failure reason as the provider's own text and never as advice from Cue.

- submit-orders: After committing a part's hold, `cue submit` writes progress to stderr before entering the provider transport for that part.

- reuse-and-auditions: When several intact recordings match, prefer the selected take and then the earliest one.

- reuse-and-auditions: A pronunciation test has at most 25 spoken words, is always optional and leaves the script's canonical line unchanged.

- reuse-and-auditions: Suggest a pronunciation check for a term only when at least two voices speak it across active scenes.

- reuse-and-auditions: An audition for a role belongs to the voice. Never store it as a hidden scene, because scenes count toward the forecast, readiness and the program.

- recover-recordings: A recorded order part's summary exposes the provider's exact `generation_id` when one was supplied. A response with no generation ID has no value for that field.

- sync-charges: OpenRouter price lookups are anonymous, even when an API key is available.

- sync-charges: A price lookup reads at most 1 MiB of response data and has a five-second deadline that covers reading the body.

- sync-charges: Billing lookups go in ledger order, wait 250 ms between retry rounds and treat HTTP 500, 502, 503 and 504 as temporary.

- sync-charges: If Cue can look up a part's cost, accept a manually reported charge only after a lookup finds no billing record or an unusable cost.

- sync-charges: A charge from outside Cue is the amount the caller reports after checking with the provider. Cue doesn't look it up.

- sync-charges: If a job and an outside charge describe the same provider request, count only the job. It has the hold, the request and a cost that Cue can look up.

- fal-orders: The fal statuses `IN_QUEUE` and `IN_PROGRESS` both mean that a job is still queued.

- fal-orders: `cue submit --wait` starts its collection window after the order's submission attempts finish. A wait of zero seconds makes one collection pass.

- fal-orders: A fal recording collected after its charge was settled stays unselected even when the job has no current selection.

- next: Present strategies as individual choices that pair each preset reference with its explanation. List the names of caller-supplied arguments, files and placeholders in `fill`.

- next: In the JSON output, put `delivery` before the other guidance fields. Project and revision metadata may precede it.

- next: Keep issue choices of equal priority in the order they were filed when truncating the editorial list.

- next: Use the same `heard` and `remaining` range entries in `cue next` review and `project.status()` listening. Use the same pending count and blockers in both approval summaries. Status can include additional detail.

- next: Once a published delivery is approved and fully heard, project-wide status summarizes final delivery and program listening. Scene scopes retain the coverage of individual recordings.

- workflow-help: Workflow pages link adjacent help topics through `previous` and `next` lists. Each `examples` entry gives the command as an `args` list after `cue`. An entry with `bind` names values from its JSON output using dot-separated fields and zero-based indexes. A later `${name}` argument slot takes that value. Starlark source is passed as a literal argument.

- workflow-help: The offline walkthrough starts in an empty synthetic project with optional local WAV inputs described where they are used. Layered examples can name the separate synthetic project `layered` in their `project` field. The examples use local operations, and the paid route explains the prerequisites for proceeding.

- workflow-help: The adaptation shows a gate or door opening and uses the sound of its hinge to convey the action. The page's `adaptation.visual_action` and `adaptation.sound` quote the action in the example story and the audible cue in the resulting scene script.

- workflow-help: The corrected recording example demonstrates the integrated strategy's rule that foreground cue start times follow script order. Its `correction.before` and `correction.after` show the violating and corrected source excerpts next to the runnable corrected command.

- workflow-help: Paid examples use the separate synthetic project `paid`. Its optional OpenRouter submission lists the key, an order-specific spending grant and provider network access next to the command in `requires`, an array of prerequisite descriptions.

- copies-and-storage: Storage verification covers the full expected inventory even after it finds damage. It distinguishes missing files from files whose bytes don't match their recorded digest.

- copies-and-storage: Copy results list orders, unsettled provider parts, and unapplied changes under `left_with_original`, in `orders`, `parts`, and `changes` arrays of references.

- mcp: The audio server attaches only audio produced by the current call. It never follows file addresses found in project data.

- mcp: Tool schemas require `expr` for `eval`, `script` for `run` and `ref` for `listen`. `eval` and `run` accept optional string maps `args` and `files`, and `listen` accepts `page`, `start`, `end`, `stereo`, `scene` and `stem` with the CLI meanings.

- mcp: An embedding Go host can use `cue.RunWithMCPAudioLimit` to lower the cap in decoded WAV bytes. A nonpositive value uses the default of 10,000,000 bytes. When the ordered attachments reach that cap, the text from the command stays intact and a text notice following the attachments identifies the omitted audio by ID.

- guide-draft-casting: When the cast is empty, preview the new voice and the draft's first spoken line together. Ask separately for the voice's delivery direction and the line's acting direction.

- recover-selected-takes: An unavailable selection appears in `production.missing_recordings` as `unavailable_selected_take` with the scene, job, and selected take reference. Guidance offers the first intact alternative in import order as an example and accepts the director's choice of take ID.

- track-scene-render-revisions: A scene render has a distinct retained reference for each scene document revision, even when those renders share the same WAV digest. Retained receipts that stored the project revision derive their scene document revision from the original project snapshot.

- identify-issue-and-order-summaries: Expose an issue's evidence source as `source_ref` and use its saved issue version as its summary revision. An order part uses its parent order's frozen revision.

- use-matching-takes: The `take` argument accepts either a take object or its retained reference. Guidance supplies the reference and prompts for a new local ID.

- use-matching-takes: The local take reports `reused` as its origin.

- keep-line-times: @spec(CUE-431) A line's start time is written as `at Nms` between its ID and its direction, as it is for sounds and pauses.

- never-reuse-cue-ids: @spec(CUE-432) Cue IDs assigned by the screenplay parser use the next `cue-N` after every one the scene has used. That includes earlier versions of its script, its takes, marks and placements, and the explicit IDs in the replacement text.

- refresh-scene-mixes: @spec(CUE-489,CUE-490,CUE-501) Whatever reads a scene's audio compares the stored mix with the takes, edits, placements and strategy it was made from, and rebuilds it when they differ. Being stored is never taken as proof that a mix is current.

- refresh-scene-mixes: Whole project sounds and envelopes carry across an integrated or layered strategy change. Layered-only gaps and placements stay in the scene and are reported as unresolved under the integrated strategy.

- limit-repair-choice: @spec(CUE-528) A repair can change audio up to 250 ms before and after the issue's range. That leaves room for a fade or a cleaner cut and stays too short to rewrite a neighboring line.

- honor-revision-requests: @spec(CUE-518) A producer's request to revise outranks the agent's own judgment under every policy. Going back to the version the producer saw brings the request back.

- honor-revision-requests: A producer approval resolves the request for the version it covers. A newer producer revision request replaces the earlier request for that target.

- reopen-program-issues: Use an enclosing placement or the reported chapter to locate a passage that moves and changes in the same edit. For a passage spanning contributions with no single anchor, use its prior program range unless the entire passage matches at a new position.

- keep-overlapped-scenes-together: @spec(CUE-670) An overlap is never dropped as a side effect of moving scenes, because its length was chosen by ear.

- finish-sent-parts: @spec(CUE-673) Waiting for a part that was sent is limited by the provider's time limit and never by the interrupt.

- finish-sent-parts: @spec(CUE-673) Once an order has a stored submission, its part summaries show durable holds. The grant still shows its allocations, including for unsent parts.

- replace-damaged-files: @spec(CUE-674,CUE-675) Replace a stored file only after reading it and finding that its bytes don't match its digest, and only with bytes that do. The name never holds a partial file.

- find-unfinished-scenes: @spec(CUE-678) A check fails for a recording of different words even though its audio is intact. A stale approval alone still never fails a check.

- find-unfinished-scenes: @spec(CUE-677) Whether a recording is outdated depends on the script inputs that a take's approval covers. A changed strategy, provider or reference alone never makes a recording outdated.

- guide-recording-orders: @spec(CUE-680) One suggested order covers the missing jobs of one scene, so that the first purchase stays small enough to listen to before the next.

- renew-copied-permission: @spec(CUE-685) Permission to send a voice's recording belongs to one project. A copy is a different production and asks again.

- renew-copied-permission: A copied permission or withdrawal identifies the project that recorded it in `origin_project`. Further copies retain that project ID in history.
