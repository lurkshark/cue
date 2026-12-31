---
depends_on:
    - audio
    - providers
    - store
id_prefix: CUE
name: cue
---

# cue

## Specs

### CUE-001
init MUST create the named root and a versioned .cue/project.json marker, return distinct stable project and revision strings, then next MUST return those identities, stage source and guidance to import a story on every reopen. Refuse to overwrite an existing project or nonempty unrelated folder with PROJECT_EXISTS.

### CUE-002
next MUST find the closest marker from the physical caller directory upward, even during intake. An explicit project overrides discovery and names only that exact root. Missing markers return NO_PROJECT and an override example without creating anything.

### CUE-003
A corrupt, unreadable or symlinked marker or linked .cue directory MUST return INVALID_PROJECT without falling through or changing either project. Resolving a symlink to a valid project root itself is allowed.

### CUE-004
Import MUST store exact nonempty UTF-8 bytes from a caller-relative or absolute file, return source ref, digest and new revision, and show MUST return that text and digest after removal of the input. Preserve Unicode and line endings. Never execute source text.

### CUE-005
status MUST list source summaries in import order without bodies. A byte-identical repeated import to the same ID reuses its ref and revision. Reject changed bytes at that ID, invalid IDs, missing files and invalid UTF-8 with distinct actionable diagnostics and no partial write.

### CUE-006
next with a source and no answers MUST lead with the first creative question, naming the source, and explain how to supply adaptation intent before choosing any model. The same project scope rules as next apply to every project command.

### CUE-007
answer MUST commit any valid subset atomically and return known fields and remaining questions. Reject unknown fields, duplicates and blank answers together. next MUST ask for the earliest missing required field, respect revisions of answers and offer integrated and layered strategy tradeoffs after creative intent.

### CUE-008
A missing editorial_policy MUST resolve to delegated. Offer consultative and autonomous explicitly. Changing mode, including after setup, requires a recorded producer choice and rationale via --reason TEXT. Reject invalid modes or missing rationale and show prior policy and current authority on reopen. A policy change preserves authored work.

### CUE-009
Preview MUST expose a readable Markdown bible and missing answers without persisting it. With all fields except optional policy answered, setup MUST freeze the preview as a versioned brief and create exactly one addressable opening draft 01 tied to the first source. Refuse incomplete setup, preserve authored content on repeat, and direct next to adaptation.

### CUE-010
Creating a voice MUST accept a narrator with just name and direction and retain optional character notes and provider voice ID independently. Expose stable ID and card revision and list summaries separately from dialogue.

### CUE-011
Updating a card MUST require the current content revision, retain its stable identity and unrelated cards, and change revision only on semantic differences. Reject missing or stale bases, empty direction and unknown fields without changing stored data.

### CUE-012
add-scene MUST append a unique draft citing an existing source. Import of the documented JSON shape MUST fill a draft or append a new scene, maintain playback order on replacement and require the current base for replacement of authored material. Show the exact ordered document and stable cue IDs on reopen.

### CUE-013
A ready scene MUST have a title, source, beat, at least one dialogue cue with voice and canonical text, and one turn with delivery per spoken cue. Reject unresolved voices, duplicated IDs, extra turns and missing deliveries with the offending subject. Drafts may be incomplete and MUST be marked as such.

### CUE-014
Accept pause, sfx, ambience and music cues with description text and positive duration_ms, optional nonnegative start_ms, without assigning speech. context MUST combine the brief, cited text, beat, notes, pronunciation entries when present, only used voices, timed cues and strategy guidance. Leave other scenes untouched on edits.

### CUE-015
A director MUST be able to retire and restore a scene at the current revision with a recorded reason. Preserve its ID, script, history and place in the source order. Show retired scenes separately. Exclude them from active work and next. Reject stale bases, duplicate transitions and reuse of a retired ID. Restoring a draft brings back its blockers.

### CUE-016
Export MUST write the committed Markdown brief or round-trippable JSON card or scene to a fresh caller path and return its base revision. Editing that copy alone leaves the project unchanged. Refuse overwrites, protected project paths and path escapes through links.

### CUE-017
Import MUST atomically replace the long-form brief at an exact base, preserving structured intake facts, strategy, policy and unrelated documents. Reject stale, empty or malformed input. history MUST identify old and new revisions and show REF --at REV MUST recover prior content.

### CUE-018
Root help MUST work without a project, describe discovery and creation and route to supported workflows. Topic and command --help MUST agree, show concrete argument shapes and valid examples and bypass dispatch even inside a broken project. Unknown topics suggest related valid entries.

### CUE-019
Each ready transition through source, interview, adaptation, casting and awaiting a recording MUST return one actionable next_args array, guidance explaining the next decision and actor, and any input placeholders. status MUST show ordered scene readiness and blockers without mutating progress. Additional commands MUST supply help as they land. Until recording import exists, explain the missing recording and offer the supported scene context action.

### CUE-020
probe MUST report input sample rate, decoded channels, frame count per channel, duration_ms rounded upward, byte digest, absolute peak and downmixed peak for PCM16 WAV. Honor ancillary chunks and odd padding. Distinguish nearly canceled stereo from actual silence.

### CUE-021
For MP3 probe MUST measure decoded audio, including both channels, and support files longer than a single audition without returning samples. Probe uses caller paths independently of project state.

### CUE-022
Missing files, unsupported formats, truncated PCM, partial final frames and undecodable streams MUST give distinguishable actionable failures with no misleading successful metadata or modifications.

### CUE-023
listen MUST decode valid half-open windows, return source identity, actual frame interval, duration and label. --out writes a new playable WAV, never overwrites. Reject invalid bounds and conflicting flags without a partial file. Preserve exact samples from a 48 kHz stereo PCM16 master in stereo mode. Include a brief reminder to choose a remedy under the applicable policy before correcting a defect. Playback grants no approval. Standalone listening requires no project.

### CUE-024
Default compact playback MUST return a bounded 16 kHz mono PCM WAV audio_url up to 20 seconds with declared mix method. If averaging cancels an active stereo signal use a stronger channel and disclose it. Preserve a quiet ending rather than normalizing it away.

### CUE-025
Stereo parts MUST cover the requested range in ordered contiguous windows of at most 3500 ms. Honor supplied whole-response byte budgets including encoding and metadata by shortening with continuation or returning a recoverable handle. For impossibly small limits return a size error. Never emit truncated base64 or silently omit a tail.

### CUE-026
A returned handle MUST remain usable on a later invocation through its stated lifetime. Show source digest, stage, time origin, length and expiry without media. A partial stereo export MUST equal the corresponding part of a full stereo export.

### CUE-027
After expiry or a source replacement, retrieving an unfrozen handle MUST fail with a specific expiry or stale-source recovery action rather than substituting different audio. Reject an arbitrary path masquerading as a handle and never overwrite a requested output.

### CUE-028
Ingest MUST preserve original bytes and format by digest, return stable take identity, scene, job, source provenance and technical measurements, and keep playback possible after removal of the incoming file. Imported media MUST remain distinguishable from provider output and carry no invented request or cost.

### CUE-029
The first valid recording of a job MUST become its raw selection. A second ID MUST preserve the first and remain available without silently replacing it. Prevent ID collisions, missing scenes, mismatched jobs, drafts, silence and invalid audio from partially changing the catalog.

### CUE-030
check MUST distinguish missing selection, failed digest, failed decode and usable imported recording for each required job, exit nonzero on missing or damaged inputs and leave all originals intact. For absent audio, next offers the appropriate import command. Never silently substitute a different take.

### CUE-031
A voice MUST accept multiple ordered local listening samples without changing generation settings and return labeled playable comparisons with source digests. Include provider voice IDs and character notes only as metadata.

### CUE-032
Setting a generation reference MUST require explicit permission and a decodable nonsilent sample. Store an immutable WAV derived from the whole take with provenance, duration and digest. A rejected replacement preserves the earlier reference. Show exactly which reference is eligible to leave the project.

### CUE-033
At the current revision the producer MUST be able to withdraw generation permission without a replacement. Clear the active generation binding and record the reason. Preserve prior media, provenance and independent listening permissions. Reject stale attempts. Restoring eligibility requires fresh explicit permission. A withdrawn binding cannot fall back to another sample for generation.

### CUE-034
Review MUST offer overlapping ordered pages covering every frame including the last, with label, stage, source hash, coordinates, scene cue context and a continuation through the listening bridge. Reopening with identical audio and settings reuses verified preparation. Detect a corrupt cached page and recover from the original.

### CUE-035
Only an explicit valid heard report MUST add an observation with exact audio identity, interval, actor and note. Reject stale identity, blank evidence and invalid spans. history MUST recover reports separately from content edits. Fetching a page or recording a note cannot approve a take.

### CUE-036
status MUST show union coverage, never double-count overlaps and distinguish unknown, partial and complete. next MUST target the earliest uncovered interval when review is next. Coverage cannot transfer between different recordings or raw and edited stages.

### CUE-037
Before a defect is filed, the first review page MUST identify who may act under the current policy. Ask for scene, time, evidence, expectation and observation. Prompt the agent to compare editing, regeneration with revised direction and appropriate acceptance, weigh quality, cost, continuity and performance risk, then record a choice before acting. Playback alone grants no approval.

### CUE-038
Build an ordered reel with 180 ms separating clips, return an index mapping each excerpt to source and reel offsets and preserve labels. File and stdin plans MUST agree. Reject missing sources, empty plans, invalid windows or duplicate source selectors without publishing partial output.

### CUE-039
Large inline comparisons MUST page within transport limits with actual offsets and exact next_args. Split long clips without loss, preserve order and never duplicate the source tail. A complete export uses stereo and reports its path. Reject conflicting export and page options.

### CUE-040
Voice comparison MUST include listening references followed by selected performance excerpts for that voice, using explicit ranges first, then confirmed spans. Without listening references, include the current authorized generation sample locally when available. Never infer upload permission from a comparison. Return unresolved lines separately. Offer level matching with per-clip gain and headroom. Leave original audio unchanged.

### CUE-041
Bind a transcript to the exact take. Map normalized words back to ordered dialogue cues, retaining segment times, unmatched text and estimated status. Reject wrong digests, contradictory ranges and out-of-bounds times. Repeated phrases MUST keep distinct positions.

### CUE-042
Show substitutions, omissions and additions with surrounding script, speaker and playable windows. Multiple cues inside one segment MUST be identified as approximate. Neither text equality nor discrepancies may record verification or failure. With no transcript return explicit untimed matches and working manual review.

### CUE-043
With just a voice ID, comparison MUST offer a representative excerpt per active speaking scene. Prefer explicit selections, then confirmed lines, then aligned estimates favoring sustained speech with little overlap. Label approximate ranges, report skipped scenes and allow manual replacement. Never upgrade transcript evidence to confirmed timing.

### CUE-044
Inventory MUST suggest people, places, named things and unusual terms across ordered scenes. Exact phrase lookup MUST also find arbitrary lowercase and Unicode terms, with cue, speaker and adjacent dialogue. Avoid accidental substring replacement inside another word.

### CUE-045
Setting or removing a reading MUST first preview affected scenes, speakers and before/after lines. Explicit apply at a current base MUST persist case-sensitive longest whole-phrase substitutions in spoken text only. Preserve script spelling and punctuation and reject invalid markup, conflicts and stale application. Both operations are previews by default. Show any blocked substitutions and never partially apply a batch.

### CUE-046
Find every occurrence from canonical text independently of transcript spelling, returning ordered scene, cue, voice, context, identity, timing source and untimed entries. Manual per-cue ranges MUST override transcript estimates. Reject ambiguous or unrelated manual selections.

### CUE-047
A playback request MUST produce a labeled, paged reel or a fresh WAV of available instances, expose skipped instances and guide manual timing for the rest. With no playable matches return the list and recovery instructions. Neither playback nor matching text marks a reading correct.

### CUE-048
Cue MUST return the actual measured interval, channel and mono peaks, RMS and bounded quiet spans in the source clock. Compare two unequal ranges side by side. On silence return finite values or explicit absence. Reject invalid ranges before analysis. A bounded window late in a long master MUST work independently of whole-file analysis limits and retain absolute timestamps.

### CUE-049
Cue MUST identify dominant sustained tones in time order with frequency, range and concentration, separating the 880 and 440 Hz example within 3 percent. Suppress invented tones on silence. Report sharp attack candidates with time and rise, grouping a single ringing hit. Distinguish candidates from confirmed sound identity.

### CUE-050
Return a valid batch plan covering long recordings with overlap and no uncovered tail. Focus modes MUST instead return labeled candidate ranges with surrounding audio, absolute offsets and counts. Endings include the final speech island. Silence has no invented events.

### CUE-051
A supplied sample MUST find repeated occurrences even with different levels, report ranked scores, suppress duplicate nearby peaks and identify weak results as uncertain. Reject silent samples. Do not turn a similarity match into a placement or decision.

### CUE-052
Cue MUST list sound IDs, planned starts and surrounding dialogue IDs. For a selected pair return planned and measured or estimated positions on the raw clock and signed line_minus_sound_ms. Positive means sound first. Mark unavailable data explicitly.

### CUE-053
Manual offsets MUST override the respective estimate independently. Return a batch-playable plan covering both events even when far apart, with labels and line text. Reject wrong cue kinds and out-of-range times. Preserve all editorial state.

### CUE-054
Expose independent revision tokens, blockers and pending, approved, revision-requested and stale states. An approval MUST bind only its target and current inputs. Reject approval of an incomplete or damaged target. Require upstream readiness for component scene approval. Bind each token to the target, current inputs and latest event for that target. Atomically reject an intervening decision or note even on unchanged content. Events elsewhere leave it valid.

### CUE-055
Persist actor, attribution source, target, token, action, rationale and chronology. A note MUST leave an earlier approval in force. A revision request MUST surface on resume. Distinguish an agent reporting a producer choice from authenticated human approval. Reject stale tokens, missing reasons and identity claims outside authority.

### CUE-056
A changed line MUST retire coverage of the affected script, dependent selection and scene without changing unaffected voice decisions or other scenes. Changing listening-only evidence may warrant review but MUST preserve matched audio. Prior versions and their decisions stay inspectable.

### CUE-057
Preview MUST identify changed fields, affected scenes, stale or reusable recordings, decisions that lose coverage and listening still needed. An unchanged input MUST produce an empty impact. Preserve the original revision, selected media, decisions and budget.

### CUE-058
A shared voice change MUST include every speaking scene and exclude others. A bible-only guidance edit MUST flag review independently of request changes. Imported audio with no provider inputs MUST report unassessed request identity. Invalid targets fail before staging.

### CUE-059
Glossary previews MUST include affected decisions, retained approvals, recording dependencies and listening work in addition to text changes. Report only affected scenes, distinguish unchanged recordings from unknown reuse, and leave project state untouched. Use the same dependency rules as other impact previews.

### CUE-060
Cue MUST persist a versioned issue against the exact audio and valid interval with a playable link. Require concrete evidence, expectation and observation, viable choices among edit, regenerate and accept, and a recommendation tied to an offered action. Reject missing rationale, stale audio and invalid times.

### CUE-061
An open issue MUST lead to guidance including the recommended action, comparison of quality, continuity, performance risk and cost, who can decide and which command records it. Preserve separate planned work and open issues. Replaying evidence never selects a remedy. From the first project listening or review response, offer the issue-reporting action with current scene and audio identity when known. Mark missing evidence as input for the listener.

### CUE-062
Under delegated policy allow a reversible local agent choice but require a recorded producer choice for significant changes and extra spending. Under consultative require the producer for every remedy. Under autonomous allow choices within the brief, subject to separate purchase checks. A blocked choice MUST explain who may act and leave the issue open.

### CUE-063
Persist one selected resolution, actor, reason and new issue version. Reject unavailable remedies, stale versions and blank reasons. A regeneration choice MUST surface revised direction as the next task without submitting. An acceptance MUST request a recheck. An edit MUST lead to audition and verification. Bind the choice to the issue version, evidence digest and policy. Policy or evidence changes require a fresh decision against verified evidence. Preserve prior rationale.

### CUE-064
Cue MUST require a selected remedy, current issue version, nonempty evidence and valid window on the applicable current audio. Acceptance rechecks the cited original. A replacement must identify a new recording. A repair must identify the committed result. Block verification of unavailable results. Reject stale, unrelated or preview-only evidence.

### CUE-065
Pass MUST record result identity, exact range, actor and outcome and close the issue. Fail MUST retain evidence and reopen a choice. A new issue may explicitly supersede a resolved one. Show only current outcomes in the handoff and all events in history. No action here grants approval.

### CUE-066
List verified earlier and matching performances separately from auditions and sound jobs with stable short refs, provenance, availability and names. Keep MUST pin the recording, reason and matching script if available. Same name and content is idempotent. Reject conflicting reuse. Missing or corrupt sources MUST remain unavailable.

### CUE-067
Compare MUST accept independent times for each short ref or name, use the shared listening bridge, retain labels and support replay of a single name across processes. No implicit selection, approval or overwriting. Reject unknown or ambiguous references.

### CUE-068
Cue MUST select a verified take for its own scene and job only, preserving every previous take and recording the reason. Reject stale base, mismatched script or job and incompatible active edits. Recompute current listening state, impacted reviews and next action on reopen.

### CUE-069
Before integrated finishing, restore MUST switch the entire saved scene and verified raw selection together between named scripts. Check the current script and selection match --from, and destination recording and attached dependencies still match. Reject missing scripts, conflicting edits or mismatched inputs without altering either name. Switching back reuses audio.

### CUE-070
eval MUST return one JSON value. Expose project.title, project.scenes, project.scene(id), project.voice(id), scene.id, scene.cues, scene.stale, scene.take(job) and project.revision with stable identities. Comprehensions and filtering MUST see the same ordered state as commands. Reject unknown IDs with subject and guidance.

### CUE-071
Run stdin and caller-relative files with functions, loops and comprehensions. Return only explicit report(value[, fields=...]) results in order plus compact execution metadata. Project location follows --project and cwd independently of script path. A user failure MUST return line and operation without publishing staged state.

### CUE-072
api MUST list available object families, accepted arguments, return types, units, modes and runnable examples for implemented symbols. Topic lookup outside a project MUST work without evaluating files. Unknown symbols suggest valid names. Extend the registry with later operations.

### CUE-073
The runtime MUST expose no ambient filesystem, process, environment, credentials, network, database, arbitrary load or implicit module execution. Reject capability misuse with a structured failure. Evaluate script strings as data except the explicit program input. eval MUST reject mutation and output effects.

### CUE-074
Enforce finite documented limits on program and argument bytes, interpreter steps, result size and execution time. Host work MUST debit decoded frames, scratch, graph and audio budgets as corresponding functions land. On exhaustion return LIMIT_EXCEEDED and leave no committed work. Supply a deterministic way to exercise small limits.

### CUE-075
Large reports MUST return bounded summaries, requested fields, total and omitted counts and a snapshot-bound continuation. show MUST page the same results without leakage after a project switch. Expired pages return a rerun action. No implicit encoded media.

### CUE-076
During a run reads MUST see prior staged changes, including affected scenes and derived stale status, while project.base stays immutable. Preview returns an impact summary and discards staged changes. A collection iteration MUST preserve membership at iteration start.

### CUE-077
Require a nonblank key and reason for --apply. Direct apply MUST validate and atomically commit all permitted changes with actor, reason, prior and resulting revisions and a receipt. A read-only or no-op execution cannot advance content. A late error, changed base or lost authority MUST leave no partial update and identify the conflict. Under consultative policy, authority is lost only for an edit that needs a producer choice it does not have.

### CUE-078
A retry using the same key, caller, project, script, imports and arguments MUST return the original successful receipt even after later changes. Reject different inputs under an existing key. A script MUST NOT elevate its mode or make a purchase.

### CUE-079
Create a narrator and character, an ordered scene citing a source, location metadata, dialogue with directions, sound cues and pauses in a single invocation. scene.script.summary() MUST reflect staged order, roles and draft blockers. Commands MUST see exactly the applied values after restart. Expose project.retire_scene(id, reason) and project.restore_scene(id, reason) with the same membership rules. project.scenes reflects staged active order. Explicit lookup still finds retired scenes.

### CUE-080
A bad cross-reference, duplicate cue or invalid duration MUST roll back the entire batch. Preview MUST show additions and preserve the existing brief and unrelated scenes. Changing strategy requires revalidation and reports incompatible direction without losing the canonical script.

### CUE-081
Audio values MUST retain digest, source rate, channels, exact frame counts, stage and time map. Resolve source selections once onto 48 kHz stereo with channel preservation, mono duplication and duration-correct resampling. Nested frame clips MUST equal direct selection. Reject contradictory units, empty and invalid spans.

### CUE-082
Silence MUST have exact length. Gain and fades MUST affect only the returned value. Zero gain adjustment preserves samples. Disallow nonfinite parameters and overlapping fades longer than the material. Reusing an input in two alternatives MUST leave both independent.

### CUE-083
listen MUST return only requested labeled audio handles with range, stage, duration, identity and expiry. A new process MUST be able to hear the exact preview via the ordinary bridge. Reject wrong-project or expired handles and offer regeneration without granting a decision.

### CUE-084
Concatenate, trim, repeat and reorder immutable selections, with explicit gaps and per-join fades. Join MUST consume the overlap once with equal-power default. Return a source-to-result map including repeated spans, gaps and overlaps. Plain zero-overlap joins MUST preserve exact frames.

### CUE-085
An interior insertion MUST add material length minus twice its overlap and preserve samples outside both joins. Replacement and removal MUST close the intended range only. Reject excessive overlaps, negative durations and cuts outside the available source. Warn and suggest nearby quieter boundaries for abrupt nonquiet cuts.

### CUE-086
Check MUST validate the selected source digest and cut list, report decoded duration, named output spans, loud boundaries, peak and overloads without writing a master. Support repeated cuts, end_ms zero through EOF, independent pauses, trims and crossfades. Fail stale sources and invalid ranges.

### CUE-087
Audition MUST produce a bounded stereo window around the selected join with source and output clocks. render with a supplied draft MUST produce a separate preview artifact and manifest without changing selection. The same frames MUST match the full preview.

### CUE-088
master MUST render the active edit, defaulting to uncut audio, with stable PCM, provenance, peak and frame count. Reject clipped output with recovery guidance before finalizing. Preserve earlier renders and allow explicit export to a fresh file. No automatic publication.

### CUE-089
Resolve takes relative to the supplied plan. Decode mixed mono and stereo WAV and MP3 at differing sample rates. Check MUST return per-line source identity, effective spans and total duration after trims, spacing and fades, plus peak, without writing output. Reject missing files, an entire trimmed line or conflicting gap and crossfade on one boundary.

### CUE-090
Render MUST use the checked order and gains and produce a new 24 kHz mono PCM listening copy. Refuse clipped results and crossfades beyond either available side. Preserve the destination and all inputs on failure.

### CUE-091
Preparing prose MUST create one ordered narrator line per nonempty paragraph with distinct suggested take paths. Preserve punctuation and mark the plan as a draft. Checking an unfinished plan MUST list all missing or empty takes together and show draft status. Block rendering until the draft flag is cleared and every line is available. Keep one line-plan format.

### CUE-092
Expose raw and active edit separately. Staging a replacement MUST update duration, mix, impact and timing immediately. A prior render value remains immutable. Validate source ownership. Allow private audition without a remedy decision. A preview never establishes authority or verification.

### CUE-093
Apply MUST commit the exact staged edit with provenance, keep originals and require rechecking its affected ranges. master and review MUST resolve the new version after restart. A linked verification must cite its current edited result. A stale source or changed policy blocks the commit.

### CUE-094
Before persisting a repair, Cue MUST derive affected unresolved issues from the scene, source and changed spans. Include shifted audio and issues awaiting verification. Require every affected issue’s current edit decision, actor authority, matching policy and intact evidence. Reject missing, unrelated or invalid links atomically. If scope is uncertain, identify the ambiguity and request clarification. Permit clearly unrelated work. Consultative corrections require a recorded producer choice.

### CUE-095
Capture the current staged inputs plus supplied edit without installing it. Each alternative MUST retain its own immutable operations, label, base, dependencies, renderer settings, impact and exact labeled stereo windows even if variables are later mutated. A separately labeled listen cannot substitute for its evidence.

### CUE-096
Only explicit --propose MUST durably save the nominated set atomically with IDs and expiry. Leave content unchanged. Preview nominations produce no actionable IDs. Reject empty sets, mixed modes, nomination during direct apply, missing evidence and any late failure without partial proposals. Require the same repair authorization for each nominated alternative as for direct application. Bind each affected decision and evidence window to that option.

### CUE-097
List and show MUST recover the whole comparison, source clocks, policy requirements and preview identity in a fresh process. listen MUST reproduce the stored preview with ordered stereo parts and no rerun. Preserve siblings for comparison and report stale or expired applicability separately.

### CUE-098
Apply MUST validate project, base revision, exact inputs, renderer, policy, decisions, caller and expiry, then commit the chosen saved operations once and issue a durable receipt without reevaluating scripts. Corresponding full-render frames MUST equal the stereo audition. Keep the source and link the chosen comparison. Recompute affected issues on apply. A new overlapping defect, changed evidence or superseded remedy blocks a saved option even with unchanged audio.

### CUE-099
Reject expired, foreign, stale, altered or unauthorized choices and siblings of a committed choice with explicit reason and fresh-preview guidance. Competing writers can commit only one alternative. A listening note alone MUST NOT invalidate an otherwise applicable plan. A note advances the decision token without changing the underlying approval or proposal applicability.

### CUE-100
A repeated successful apply MUST return that specific historical receipt without reactivating it after newer work. next MUST expose pending choices or the affected verification window after selection. Reject verifying a discarded alternative as the chosen repair.

### CUE-101
Keep and replay MUST bind the exact active cuts and rendered digest independently of later edits. A named comparison MUST allow original, replacement and repaired windows in one labeled reel. Reject corrupt or unrepeatable saved edits.

### CUE-102
Cue MUST list prior edit IDs, reasons, parents and current flag. Resolve an old direct edit as well as a proposal without recreating it in new code. Allow staging a prior version as a new edit with normal validation. Preserve newer history and never relabel the old commit as current.

### CUE-103
Expose independent raw and edited progress, map result frames to source spans including both sides of a crossfade, and mark generated silence. The active repair MUST lead to affected output windows on resume. Raw observations remain available without granting edited coverage.

### CUE-104
Bind a heard interval to the exact edited audio identity. If the edit changes, earlier progress MUST remain attributable without covering different output. Restore the earliest outstanding check and identify the verified edit after a later pass. Reject raw clock offsets offered for edited evidence.

### CUE-105
Expose the same ordered statuses, coverage, review tokens, impacts, pending approvals, comparison and verification evidence as the commands, filterable by scene and target. Querying MUST never mutate state. Probing, analysis, windows and term matches MUST work on staged media with their actual time coordinates.

### CUE-106
Permit recording an issue, an authorized agent remedy and verification via staged calls with the same validation as commands. No script may impersonate a producer, self-approve, relax policy or authorize a purchase. A failure anywhere in a multi-issue batch MUST leave all issue versions intact. A combined repair MUST validate all affected issues including staged ones, even if a script omits their links. A failed batch cannot commit audio.

### CUE-107
Import MUST capture an immutable whole recording or exact selected excerpt as a reusable stereo asset with source hash, span, sample count, ID and output digest. Allow extraction from a superseded recording. Validate duration and non-silence. Never alter the original.

### CUE-108
List, listen, inspect and export by stable ID across sessions. Hosted creation MUST obey preview and atomic apply. Reject colliding IDs, invalid ranges or damaged media. A later source edit MUST leave a stored extraction playable.

### CUE-109
Apply fades and linear gain first, then optional highpass_hz and lowpass_hz on both channels. Verify measurable rejection of below-band and above-band tones and preservation of in-band content. Bypass MUST preserve the dry signal. Reject nonfinite, inverted and out-of-band settings before output.

### CUE-110
Scale stereo difference with width from 0 to 2, preserving the midpoint. Pan from -1 left to 1 right attenuates the opposite channel. Optional acoustics.end_pan MUST sweep linearly over the direct signal. Report invalid ranges and preserve the input.

### CUE-111
Apply up to twelve nonrecursive returns from filtered mono before direct panning, with independent pan, negative gain, optional low-pass and 1–500 ms delay. Preserve direct onset and include the final tail. A single impulse MUST produce returns at the exact frames. Hosted and file versions MUST agree.

### CUE-112
Place one sound repeatedly, sum overlaps at exact scene frames, support trim, fades, gain, pan and acoustic settings independently per occurrence and extend duration through the final decay. Host inspection MUST expose resolved spans, location, gains and dry identity.

### CUE-113
adjust_gain adds dB, set_gain replaces it. Replace or remove one placement without altering siblings. Apply MUST change only relevant mix and review identities. Reject duplicate placement IDs, invalid settings and overload at final encoding. Keep earlier playable results. When a placement replaces or masks disputed audio, require the same affected-issue check on commit.

### CUE-114
Persist manual confirmed line spans and named point markers in the original clock. Resolve an after-line placement from the confirmed end plus offset. Source-anchored placements MUST follow retained material through edits. Timeline placements MUST remain fixed. Report the resolved output clock for each.

### CUE-115
Reject conflicting anchors. Estimates alone never establish confirmation. Missing, partially cut, removed or duplicated anchors and changed takes MUST flag the affected placement, block final rendering and preserve the last good result until explicitly remapped.

### CUE-116
Apply envelope gain to the finished dry scene before new placements. Ramp linearly in amplitude from unity to target and back within each interval. Mute reaches exact zero. Outside frames and overlaid sounds MUST be unchanged. Support gain from -96 to +24 dB.

### CUE-117
Reject overlapping or out-of-bounds intervals, incompatible targets and fades longer than the interval. A changed dry digest MUST invalidate affected timings until rechecked. A local replace_ms placement may suppress the original only for a validated span fitting both signals. Guidance MUST warn about dialogue under the patch. Muting a disputed interval or replacing it requires current edit authority before persistence.

### CUE-118
Cue MUST construct a stereo dialogue timeline from the selected performance. Support ordered named gaps at valid original offsets with boundary fades and optional leading silence. Preserve explicit fixed pauses. Rebase later positions exactly once. Return the named gaps, source map, speech spans and chapter-local clock.

### CUE-119
Cue MUST resolve isolated selected effects, ambience and imported music by cue and digest. Place each relative to start, a named gap, speech end or finish plus signed offset. Apply trim, requested peak normalization, fades, gain, pan and treatment once. Reject missing or stale layers, conflicting anchors, unsafe cuts and out-of-bounds starts with the responsible ID.

### CUE-120
An effect insert MUST advance the next line by each ordered offset and trimmed direct duration plus the final hold, which defaults to zero. Recalculate from source frames after every trim. Place subsequent effects relative to the preceding direct end. Reflections may overlap later speech and extend the render without delaying dialogue. Reject invalid or repeated effect IDs, negative insert offsets and nonquiet cuts.

### CUE-121
Cue MUST repeat ambience to an explicit end anchor, using equal-power overlap and trimming the final repetition to the requested frame. Require enough source for both edges, at least three fade lengths. Reject an empty loop, an end before start and unsupported negative fade.

### CUE-122
A negative duck_db MUST lower only the configured layer during speech, with 20 ms detection windows, merged short breaks below 500 ms, an anticipatory ramp up to 120 ms and recovery over 400 ms. Expose active spans. Preserve levels when disabled and avoid treating an empty tail as speech.

### CUE-123
Export aligned lossless dialogue, effects, ambience, music, unscored and master artifacts with the same frame count and a manifest of input hashes, ranges, gains and peaks. Quantized stems MUST sum exactly to unscored and then with music to master on unclipped material. Reject overflow without partially visible output.

### CUE-124
Committing a layered draft MUST make it the active mix for master and assembly. Changing only an effect gain leaves unrelated stems and all selected recordings byte-identical. Review impact MUST identify the changed mix and preserve unrelated approvals. Cold replays MUST match. Require repair authorization for affected issues on layer commits even when dialogue is unchanged.

### CUE-125
Cue MUST produce a new editable draft from ordered cues, selected recordings and optional bound transcript. Associate effects with preceding dialogue, narrow candidate quiet boundaries using line context, then check local audio. Resolve multiple lines in one segment or mark uncertain. Include room start and explicit score instruction. Work without a previous edit.

### CUE-126
Without timing evidence Cue MUST report candidate silences and ambiguous associations honestly. Honor supplied manual timing overrides, reject stale templates, preserve the previous draft and avoid committing suggestions as verified anchors.

### CUE-127
Audition MUST isolate a requested cue in context or return ordered windows for all cues. Each refinement creates a separate draft. Change only the requested input when refining a boundary, hold, offset or level. Preview frames MUST match the corresponding full draft render. Resizing an inserted effect or offset MUST recompute the gap and move downstream speech once. Preserve independent fixed pauses. Level changes cannot shift speech.

### CUE-128
Assemble integrated and layered editions from verified active scene renders in playback order. Accept default gap_ms and per-scene gap_before_ms with zero initial default. Resolve order, leading silence, extensions and end-exclusive chapter frames. Program durations MUST be able to exceed a single-scene audition limit. Use only active scenes. Retiring a chapter leaves prior masters, takes and decisions inspectable. On restoration revalidate dependencies before reuse. An empty roster cannot render.

### CUE-129
Check MUST return deterministic complete-program digest, duration, chapter IDs, dry and rendered digests, input revisions, frame ranges and peaks without registering a delivery. Rendering MUST provide a lossless stereo master and individual chapters. Corresponding PCM ranges MUST match. Reject gaps referencing unknown scenes and oversize RIFF before publishing output.

### CUE-130
Expose an independent editable value of the active program. Reorder chapters once each, override gaps, apply bounded stereo overlaps and place a sound at an absolute program time or relative to a chapter. Preserve chapter-local placements. A gap and overlap at one join MUST conflict. Include overlap and tail extents in the manifest.

### CUE-131
Require dry pins for timed overrides. Include each active scene exactly once. Reject retired, duplicate or omitted chapters, stale bindings and impossible transitions. Flag overrides orphaned by retirement and offer remapping. Committed changes MUST invalidate only dependent assembly reviews. Unrelated recording and scene selections MUST survive. Resolve program anchors after gap changes. Direct assembly changes MUST check all affected repairs, including timing moves across chapters, before committing.

### CUE-132
A matching assembly manifest MUST locate exact occurrences by dry asset identity, with scene and program offsets, applied treatment and requested context. Verify the master digest and chapter bounds. On raw media offer similarity matches explicitly marked approximate. Reject inconsistent supplied manifests.

### CUE-133
Manual positions and labeled audio selections MUST produce the same indexed stereo comparison path. Optional level matching reports gains, preserves relative channels and prevents overload. Hosted before/after comparisons align by placement identity in both manifests or ask for ranges when unresolved. Export only to new destinations.

### CUE-134
For a searchable sample and verified manifest, one reel MUST merge exact placements with approximate waveform matches elsewhere in the program in chronological order. Prefer known placements and suppress approximate hits overlapping their direct spans or tails. Label provenance, times and uncertain matches. If similarity search is unavailable, retain verified placements with a diagnostic. Use the same behavior from hosted code.

### CUE-135
Freeze complete staged programs, placements, gaps, scene edits, named issue links and input pins. A comparison MUST preserve sibling independence and list changed scenes, impacted decisions and windows in explicit clocks. Require a current link and covering window for every affected repair. Reject omitted links, missing evidence or mismatched issue scope before saving any option.

### CUE-136
Restore exact stereo preview parts after restart without recomputation from mutable files. Apply exactly one complete program atomically through the existing conflict and retry rules. Compare every selected window with its final frames. Verification MUST reject a wrong chapter, unrelated window or stale render. Map each pending check to its own resulting range and issue version. Verifying one MUST leave the others pending across restarts.

### CUE-137
Cue MUST return stable IDs, actor, decision reason, active flag, parent and changed scenes in chronology. Retrieve a complete stored assembly or one chapter's overrides including explicit gaps as an independent value. Original program audio and selected previews remain addressable.

### CUE-138
A new candidate MUST allow recalling one chapter into the current edit while keeping other chapters, order, sounds and decisions. Revalidate dependencies and reject stale pins. The resulting commit MUST have the previous current edit as parent. Missing history MUST give an actionable error.

### CUE-139
Cue MUST apply explicit master gain and peak ceiling to the whole assembled stereo signal. Report pre/post peaks, gain, format, frame count and digest. Default leaves compliant PCM unchanged. Block overload, nonfinite samples or a ceiling violation with an actionable gain adjustment. No silent clipping or hidden normalization.

### CUE-140
Export MUST copy verified bytes to a new path without registering approval. Publish MUST register a committed current render with stable ID, media digest, settings and manifest. Refuse temporary, stale or corrupted results. Repeated publication of the same revision and settings MUST avoid duplicate facts.

### CUE-141
Cue MUST lead with the current playable delivery, first listen action, pending decisions, open issues, verified fixes and reusable recordings even when script approvals are pending. If edited, report the last playable version as stale with affected chapters and reasons. If damaged, identify the failure and offer an intact alternative or rebuild. No implicit render.

### CUE-142
Cue MUST record a human program decision against exact revision and media identity. A change creates a new unapproved target while preserving the older decision. Neither program acceptance nor verification may change component approvals. Support reopening a prior decision with a reason.

### CUE-143
Delivery review MUST page through the complete long master and transitions. Term playback MUST use confirmed output mappings or explicit current chapter offsets. Never silently transfer source ranges through deletions. Preserve listening coverage by exact stage and identity.

### CUE-144
Read a # cue JSON header with API version, description, capabilities and typed arguments. Resolve explicit project:lib/NAME.star imports. Registration MUST pin exact source and transitive digests. List and inspect without execution. Named runs keep the committed version until re-registration. Unregistered file runs use current files.

### CUE-145
Cue MUST validate required string, bool, int and number arguments with defaults and numeric ranges before calling the recipe. Treat argument values only as data. Reject repeated, extra, missing and incompatible parameters. Include the effective arguments and dependency identities in receipts and retry checks.

### CUE-146
Provide pure setting factories with explicit imports. Load from project libraries only within their namespace. Reject cycles, traversal, symlink escapes, unknown versions, host effects at module load and dependencies beyond 16 libraries or 256 KiB. Calling the same factory twice MUST leave the original settings independent.

### CUE-147
Intersect declared, caller and mode capabilities for project.read, audio.render and project.edit. An import cannot widen privileges. A pinned review-joins built-in MUST list and audition actual join contexts without applying changes. Project recipes cannot shadow built-ins.

### CUE-148
Explicit save MUST create a named copy with staged local content, frozen provenance and reusable audio while preserving its parent. A new process MUST discover the copy as its own project. Further edits, choices, hearing notes and approvals in either copy cannot alter the other. No inherited live grant or duplicated spendable balance.

### CUE-149
Reject existing names, invalid paths, conflicting modes and failed or canceled recipes without publishing partial copies. Reading immutable data from the copy MUST remain possible when working independently of parent state. Exclude unreferenced temporary previews, credentials and disposable caches. Saving a staged correction requires the same authority as applying it.

### CUE-150
A saved copy MUST preserve decisions, approvals, hearing notes, issue history, verified cited audio, retained direct auditions and pinned recipe versions. Validate referenced evidence before exposing the copy. Corrupt or missing evidence fails the save with the affected reference. Staged edits invalidate only the dependent reviews in the child. Exclude unrelated scratch material.

### CUE-151
Copy pending comparisons with their complete frozen evidence. Applicable choices MUST receive child-local identities bound to the same inputs, authority requirements and original expiry. Remap local references without accepting parent IDs. Show invalidated choices as stale. Neither saving nor applying in the child changes parent selection or proposal state.

### CUE-152
Deduplicate matching immutable audio by verified digest across related saves. Report logical bytes, distinct objects, membership and integrity. Modifying a working file MUST NOT change another copy or the recovery source. Detect missing, substituted and corrupted members explicitly.

### CUE-153
Export exactly a listed verified object by its recorded path without overwriting an existing file. Reject traversal, linked paths and corrupt objects. Offline detached copies MUST continue with local media and report when shared recovery is unavailable. Detaching a copy MUST retain local access to cited evidence and proposal playback, subject to the original expiry and integrity checks.

### CUE-154
An identical second render in a fresh process MUST reuse verified artifacts without decoding every unchanged source. Key on exact media, edits, settings and renderer version. Recompute changed dependencies. The bypass path MUST independently reproduce complete output and chapter hashes.

### CUE-155
Verify MUST report corrupted entries. A hit with missing or corrupted data MUST recompute safely. Clear MUST affect only replaceable cache in the selected scope, never a delivery, original, proposal or ledger. Refuse destructive traversal and linked targets.

### CUE-156
Expose reused and recomputed frame ranges. An isolated level change MUST reuse unaffected dry chapters and unaffected regions in a long changed chapter. Expand invalidation over old and new spans, fades, dependencies and processing tails. Conservatively render a whole affected chapter when timing changes.

### CUE-157
Warm and bypass renders MUST match for cross-boundary excerpts, overlaps, filter history, ducking and delayed returns. Changing a gap shifts chapter positions without invalidating unrelated dry masters. No proposal, private audition or cache hit may mutate an editorial selection.

### CUE-158
A short audition of a long program MUST succeed within a documented working audio memory budget smaller than the complete decoded program. Use the existing host limits and report peak retained audio bytes for this check. Bound temporary storage and clean up after failure. Preserve absolute frame coordinates and channel identity without requiring a particular buffering algorithm.

### CUE-159
Connected copies MUST reuse verified identical dry masters across processes, report cache ownership and leave approvals, current selections and proposal state private. A changed scene misses only its affected dependencies. Concurrent publishers MUST never expose partial entries.

### CUE-160
A missing or invalid share MUST fall back to safe local computation and report scope. A child clear MUST preserve the owner's cache. A detached copy and a full bypass MUST produce identical audio and retain access to local inputs.

### CUE-161
Cue MUST ship versioned integrated-scene@2 and layered-scene@2 via OpenRouter and integrated-fal@1 and layered-fal@1 with Seed jobs routed through fal. It also ships integrated-scene@1 and layered-scene@1 for projects that use them, listed after the others. List layout, cost basis, reference requirements, limitations and agent guidance during intake. Let custom definitions work without rebuilding the binary. Pin the chosen definition to the project.

### CUE-162
Cue MUST validate route adapter, via, model, supplier and required placeholders. Integrated Seed uses cast, sounds and notes fields. Layered Drama uses direction, delivery and reading. Seed sound uses seconds and description. Reject missing, duplicated, unsupported fields, mixed layouts, unsafe paths and mutation of an existing version. Treat guidance as data.

### CUE-163
Preview and activate a new version without changing canonical cues, source, voice IDs or prior selections. Detect missing bindings and changes to effective job dependencies. Guidance alone MUST NOT force regeneration. Never execute a project strategy or contact a service during selection.

### CUE-164
Cue MUST compile exactly one performance job for a ready integrated scene. Render recording constraints, numbered cast and seconds timeline, timed effects, ambience and pauses, and directed dialogue in cue order exactly once. Apply glossary only to speech. Keep music out. Reject ambiguous beat anchors, markup in canonical words and directions splitting a glossary phrase.

### CUE-165
Cue MUST assign @Audio1 onward in first-speaking order, each voice once with direction and verified permitted WAV. Recompute slots when speaker order changes. Missing, mismatched, silent or unpermitted references block compilation with the voice ID. Never attach a listening sample.

### CUE-166
Prompts MUST show model-facing text and ordered reference digests without audio data or agent coaching. Explicit compile export MUST include full model inputs, including the reference data. Provider envelopes are a separate concern. plan and hosted values MUST expose an equal stable request digest sensitive to model, route, exact prompt and audio bytes, independent of file location, summary order and guidance. Keep exports local and avoid overwrite.

### CUE-167
Cue MUST generate one fish-audio/drama-3 performance of ordered voice and directed text pairs, bracketed acting direction and pronunciation-aware readings. Preserve canonical punctuation and words when stripping allowed acting tags. Reject changed speech, invalid nested tags, ambiguous beat syntax and missing fish_id. Reject acting markup inside a multiword pronunciation and retain valid tags adjacent to the phrase. Surface the affected turn in glossary previews.

### CUE-168
Generate one Seed job per sfx or ambience cue keyed by cue ID with decimal seconds and description via its own route. Omit pauses and score from purchases. A changed sound template, duration or route MUST invalidate exactly the affected jobs. Editing speech MUST leave unchanged sound jobs reusable.

### CUE-169
Guidance MUST walk a director from fidelity, duration, voices, recurring motifs and pronunciation through source excerpts, audible action, named speakers and location continuity. Distinguish a faithful reading from dramatization. Include a concrete example of adapting a visual action for the ear.

### CUE-170
Context MUST explain the selected adapter's prompt structure, inline acting notes, timing, effects, prohibited markup and attachment rules. Show one valid example and one correction for the current layout. Changing only the agent guidance MUST affect the next context without inserting guidance in the model request.

### CUE-171
Cue MUST match a compiled request and recording only after recomputing request and byte identities and checking decode. Report per-job matched, missing, stale and invalid distinctly. An external take without a receipt stays playable and unassessed for remote reuse. Reject mismatched receipts without binding them.

### CUE-172
Reverting a prompt MUST rediscover an intact matching earlier recording. Detect identical jobs across scenes without duplicate work. Changing a listening sample or local edit leaves request identities unchanged. Changing a permitted generation attachment MUST list only dependent speakers, scenes, recordings and downstream review impact. Withdrawing permission blocks fresh compilation for dependent roles. Preserve existing takes and historical receipts without treating them as current authorization.

### CUE-173
For compiled jobs, setting or removing a pronunciation MUST preview the exact changed and reusable requests by job and the associated approval and review impact. Unaffected sound jobs remain reusable. An unchanged spoken result preserves the request. Report conflicts between pronunciation and acting tags before applying.

### CUE-174
Cue MUST price Seed performance as 2500 micros per second rounded up to a whole micro. Estimate milliseconds as 500 per spoken word after pronunciation, plus 1000 per dialogue line, pauses and sfx durations, at least through the latest timed effect or ambience end. Price isolated Seed sounds by requested duration only. Show the basis.

### CUE-175
Cue MUST price Drama using 10 micros per UTF-8 byte of directed text, including acting tags. Aggregate per-job and per-scene amounts in scene order across both layouts, before reuse. Require directed text but no voice attachments, Fish IDs, credentials or network. Disclose missing bindings, drafts and exclusions for cast, tests and retakes. Price fully directed active drafts and flag them. Exclude retired scenes. Incomplete direction yields a separate blocker.

### CUE-176
Cue MUST report partial known totals, blocked scenes and unknown job counts. Withhold a complete total when any are unpriced. Show suggested holds with 50 percent extra for duration jobs rounded up and exact text price otherwise. Never reserve funds or mint submittable requests here.

### CUE-177
Cue MUST return per-job model, provider, duration or bytes, references, fingerprint, estimate, proposed reserve and action. Freeze a retrievable expiring quote for eligible committed requests. Group exact duplicates and exclude reuse, duplicates and unresolved jobs from new spend. Distinguish zero cost, unknown cost and blocked work.

### CUE-178
Recheck current committed request and attachment inputs on quote inspection. A stale, expired or preview-only quote MUST explain how to refresh and cannot be submitted. A staged hosted quote MUST reveal impact without making a purchase or granting authority.

### CUE-179
Cue MUST quote a single dry original voice reading one dialogue line, glossary applied, even for a draft with no assigned voice or reference. Exclude surrounding prose, scene sounds, provider voice IDs and prior audio. Warn before purchase for short or risky durations, suggest a varied 6–20 word line, reject empty or over-25-word auditions. Match hosted and command requests. Produce distinct quote identities for different directions.

### CUE-180
Cue MUST convert a successful authorized audition to a whole immutable WAV with the selected voice, original digest and provenance, validating actual duration of 2–30 seconds. Never pad by repeating the source. Reject wrong job type, stale bytes and unauthorized replacement. Staged reference assignments require the same independent attachment permission on apply. Allow a separate listening-only comparison without generation permission. Reusing a prior audition after withdrawal requires fresh permission. Replaying an old edit never restores permission.

### CUE-181
Cue MUST quote one short spoken line using the selected voice and exact approved reference. With --term extract a bounded contiguous phrase containing the requested occurrence even from an overlong line. Reject missing or ambiguous occurrences with actionable alternatives. Preserve canonical text and show the exact spoken variant and optional cost.

### CUE-182
During estimate and review, Cue MUST surface recurring readings across voices with existing audition, test or matched take evidence prioritized before any optional purchase. Link actual comparison commands and identify uncovered speakers. Avoid duplicate test suggestions. Never include optional tests in the main estimate.

### CUE-183
Allow a scoped pronunciation note for a speaker and term with reason and evidence. Show intentional variants separately from unreviewed differences. Superseding an exception MUST preserve the older note and identify affected cues without marking unrelated lines defective.

### CUE-184
OpenRouter speech bodies MUST carry model, input, response_format mp3 and provider.only for upstream routing. Seed model bytedance-seed/seed-audio-1-5 uses a prompt string and input_references in cast order, type input_audio with input_audio.data as WAV data URI. Drama uses the ordered voice/text array. No unused references on sound or uncast jobs.

### CUE-185
fal Seed MUST use endpoint bytedance/seed-audio-1.5/text-to-audio, prompt, output_format mp3 and ordered audio_urls for permitted WAVs. Enforce at most six references, each 2–30 seconds and at most 15 MB. Reject incompatible models or adapters. Layered fal dialogue remains on OpenRouter.

### CUE-186
For OpenRouter, Cue MUST issue only GET https://openrouter.ai/api/v1/models?output_modalities=speech and identify configured speech models and price units. For fal, call the v1 models pricing endpoint with encoded endpoint_id and Key authentication from FAL_KEY. Show provider rates apart from offline assumptions. Never send project text or samples.

### CUE-187
Missing credentials for authenticated calls, invalid currency or units, absent model and malformed responses MUST yield actionable provider-specific diagnostics without disclosing secrets or mutating offline rates. Reject redirects and bound response bytes and wait time.

### CUE-188
Persist nonnegative cumulative project limit in integer USD micros, default zero. Show confirmed, held, unreserved unknowns, available, pending and overrun separately across restarts. Setting zero MUST stop future purchases without deleting charges or unsettled holds. Reject overflow, negative and fractional values.

### CUE-189
A grant MUST bind project, request digest, provider, exact permitted attachments, amount, reason and expiry. Reject stale or foreign quotes, insufficient reservation, expired grants or missing authority. Require explicit acknowledgment of unknown rates. Creating a grant alone never initiates an attempt. Expose no grant-minting or submission capability to hosted code. Bind each attachment to its permission revision independently of the audio digest. Saved copies inherit no usable grant or budget.

### CUE-190
Before sending, Cue MUST revalidate quote, grant, attachment permission, policy, request fingerprint and available budget. Require OPENROUTER_API_KEY for new live work. On failure report the specific blocker with no POST or new hold. A provider-side cap is optional. A committed edit cannot trigger submission. Withdrawal invalidates affected outstanding quotes and grants even if identical bytes are later authorized again. Identify the affected voice and how to recast. Preserve unrelated permission and billing records.

### CUE-191
After durably reserving, Cue MUST send one POST to https://openrouter.ai/api/v1/audio/speech with Bearer authentication and only the exact compiled body. Use the same adapter for the built binary and RunWith. Demonstrate delivery only through an intercepted transport. Capture X-Generation-Id when supplied and explicitly record its absence otherwise. Retain provider, job, estimate and request identity. No credentials in output, history or receipts.

### CUE-192
Persist a verified, nonsilent MP3 and receipt before marking ready. Judge a complete successful response by its decoded bytes, whatever its Content-Type. Reopen as a playable take or casting/test result with provenance. Preserve prior selections and all component decisions. A new scene with no prior selection uses its matching take. Other content, invalid bytes, redirects and interrupted responses MUST NOT become ready or overwrite earlier files.

### CUE-193
Before the transport observes a request, other invocations MUST see an attempt and its exact hold. Serialize budget checks with durable reservation. Competing different requests that only fit one at a time MUST yield one submit and a budget refusal. Block new orders with unreserved unknown costs.

### CUE-194
Identical concurrent submissions and repeated commands after restart MUST reuse an existing receipt or return the pending attempt, never another POST or hold. An attempt without a delivery stays pending until its charge is settled. Check cache before requiring new spending. A known damaged delivery requires recovery. Repeated intent cannot silently regenerate it.

### CUE-195
On ambiguous timeout, transport error or invalid delivery, Cue MUST retain the attempt and hold as uncertain, expose recovery instructions and block duplicate submissions until the charge is settled. Distinguish provider HTTP rejection evidence from connection failure. Do not assume a zero charge or automatically retry an ambiguous POST.

### CUE-196
If local receipt and bytes are complete but ready status was interrupted, recover MUST validate the saved request, digest, decode and all recorded provider identifiers before atomically marking ready without a network call. Reject missing, partial or mismatched evidence and keep the hold. Repeating recovery is idempotent.

### CUE-197
When the response never supplied a generation ID, a complete verified local delivery tied to that attempt MUST recover as playable with billing unresolved. Keep the hold and block resubmission. Distinguish this from an ID removed from a receipt or conflicting with the attempt. Reject inconsistent records without changing the hold. Never invent an identifier.

### CUE-198
Cue MUST use an authenticated GET to https://openrouter.ai/api/v1/generation?id=REMOTE_ID. Verify data.id, accept nonnegative decimal data.total_cost and round upward to whole micros without float drift. Mismatched IDs, malformed costs and absent data retain holds. Settled jobs skip lookup.

### CUE-199
An explicitly verified manual charge MUST settle a missing ID, fal job or uncertain attempt once, including a confirmed zero. Reject conflicting settlement, missing reason and invalid amount. Replace the hold with the actual charge and show excess per job and in aggregate without double counting. Preserve uncertainty about delivery separately. A recovered delivery without a provider ID MUST skip remote lookup and offer manual settlement while remaining playable. Until settlement retain its full hold.

### CUE-200
Cue MUST attempt each unsettled OpenRouter remote ID, persist successes immediately and report skipped and outstanding jobs. Zero wait means one pass. Retry only billing GETs for delayed metadata, 404, 429 and transient server errors within one shared bounded deadline. A settled retry performs no request.

### CUE-201
Report holds, charges, overruns and actionable recovery from the same ledger in hosted summaries and resume guidance. A zeroed project MUST still permit reconciliation. Neither remote lookup errors nor an interrupted batch release unresolved funds.

### CUE-202
For an authorized fal quote, Cue MUST require FAL_KEY and send the validated body to https://queue.fal.run/bytedance/seed-audio-1.5/text-to-audio with Key authentication under the same reservation rules. Validate request_id and persist queued state without a second submission on retry. The same attachment authorization checks apply before enqueueing. Reject withdrawn references without a request.

### CUE-203
Cue MUST use GET under https://queue.fal.run/bytedance/seed-audio-1.5/requests/ID/status and preserve queued work on IN_QUEUE or IN_PROGRESS. Verify identity and fetch the corresponding result only on COMPLETED. Reject unknown or conflicting states without inventing completion.

### CUE-204
Accept only HTTPS audio.url at fal.media or a true subdomain with no credentials, explicit port or redirects. Send no provider authorization to the media host. Bound and verify audio before binding its receipt. Keep the cost outstanding until confirmed manually. Repeated polls MUST reuse the local result.

### CUE-205
A regeneration task MUST link prior recording, issue, decision version, revised request, applicable grant and delivered alternative. Reject unchanged duplicate orders, unrelated grants or an agent authorizing extra spending under delegated policy. Preserve the prior reading by name before the revised request changes selection.

### CUE-206
On replacement arrival next MUST offer both actual takes and an explicit comparison action with independent windows. Allow keeping either after review. Require verification against the adopted recording or a documented acceptance decision. Display the confirmed incremental cost and preserve discarded media for extraction.

### CUE-207
When actions compete, Cue MUST preserve any playable delivery link and prioritize unresolved purchase exposure, pending editorial authority, applicable choice or verification, incomplete production work, then remaining approvals. Return actionable next_args, rationale, actor and a compact indication of the other open categories. Never conceal a current delivery behind a script approval.

### CUE-208
Expose the relevant scene, current media stage and time units, missing inputs, related decisions, cost exposure and targeted help topics. Replaying a suggested read-only action in a new process MUST target that same project revision or identify the conflict. Missing assets or obsolete previews MUST yield recovery actions without automatic purchase. Skip retired work and its reviews while surfacing any outstanding financial exposure. Preserve old deliveries and identify outdated membership.

### CUE-209
Cue MUST expose discoverable paths for adaptation, casting, optional term quotes, timing pairs, pre-retake preservation, issue choice, correction, layered assembly, publication and billing recovery. Supply at least one concrete safe command per workflow with placeholders distinguished from valid arguments. Explain the four independent authority checks. A first-time listener MUST be able to reach the remedy comparison and decision flow directly from playback without a preexisting issue.

### CUE-210
Offer executable embedded examples for a three-option repair, a location-dependent recurring sound and an audit of outdated voice attachments. Examples MUST run on documented synthetic data in preview without grants or prior scripts. Return labeled evidence and a bounded summary. Provide one-step lookup from related command help.

### CUE-211
Produce a compact verification report of chapter and master hashes, exact frames, selected take provenance, reused requests, unresolved issues, heard versus uncovered intervals, approval scope, holds and confirmed charges. A cold check MUST independently reproduce the selected output without modifying content, spending, decisions or selected versions. Report the policy and decision used for each repair and distinguish recovered audio with missing billing identity from settled work.

### CUE-212
A missing chapter, altered source, obsolete selection, stale approval and outstanding hold MUST be distinguishable with affected targets and recovery actions. A technically intact but artistically unapproved or incompletely reviewed delivery MUST remain identifiable as such. Do not equate an intact file with a human verdict.

### CUE-213
When a complete, verified recording arrives but the catalog cannot record it, Cue MUST keep its exact bytes, and its generation ID or the absence of one, with the job across restarts. Submit still fails and names the job. Once the catalog is usable, `recover JOB` MUST make the recording ready without a network call or another hold.

### CUE-214
Recovery MUST reject a kept recording if its bytes, job or generation ID differ from what arrived, and leave the hold unchanged. A kept recording MUST NOT be playable, selected or reused before recovery succeeds.

### CUE-215
When another process holds the catalog past the wait, a refused command MUST change nothing and return `CATALOG_BUSY` with a hint to retry it. A damaged or inaccessible catalog MUST return a different code. If a provider has already responded, submit reports the delivery failure and points to recovery instead.

### CUE-216
Once a failed or uncertain attempt is settled and has no recoverable delivery, submitting its request with a new quote and an unused grant MUST place exactly one new order, subject to every usual pre-submission check. The settled attempt keeps its status and charge. Replaying its original quote or grant MUST return that attempt without a request.

### CUE-217
When an unsettled attempt without a delivery already covers a job's exact request, estimate MUST report action `pending`, name that attempt and exclude the job from new quotes and totals. The attempt's own next action leads to polling, recovery or settlement.

### CUE-218
When a completed `sync-cost` lookup finds no usable cost for a retained generation ID, `charge` MUST accept an explicitly verified amount for that job. Before such a lookup, or after an authentication or connection failure, `charge` MUST still refuse and point to `sync-cost`.

### CUE-219
When a COMPLETED request's result returns HTTP 400 or 422, poll MUST exit nonzero and mark the job failed with its `failure_code` and `http_status`. The hold stays until the charge is confirmed. Later polls MUST report the same failure without a request.

### CUE-220
After COMPLETED, any other unsuccessful result response MUST leave the job queued and pollable, and show its `failure_code` and `http_status`. Once the charge is settled, a new quote and an unused grant can order the request again. The earlier job stays pollable, and a recording that arrives late MUST be retained as its own take.

### CUE-221
When fal accepts a request but the catalog cannot record it, submit MUST fail, report the job and `request_id`, and keep that ID with the job across restarts. `recover JOB` MUST restore the queued job without a network call or second submission. Polling then continues normally.

### CUE-222
Cue MUST record its current schema version in every catalog it creates, including one created for a saved working copy.

### CUE-223
The first command to open an older or unversioned catalog MUST upgrade it to the current version in one transaction, with every project record and the content revision unchanged. Simultaneous first commands MUST both succeed. An interrupted or failed upgrade leaves the catalog as it was, and the next command can retry.

### CUE-224
When a catalog's version is newer than Cue supports, every command that uses the project MUST fail with `CATALOG_TOO_NEW`, state both versions and recommend updating Cue. It changes no project file and contacts no provider. Help still works.

### CUE-225
When a script or expression holds more than `memory_bytes`, Cue MUST stop it, return `LIMIT_EXCEEDED` naming `memory_bytes` as one JSON object, and commit nothing. This applies to every command that runs a script, including saved and built-in recipes.

### CUE-226
The memory limit MUST also stop one operation that asks for more than the computer can supply, such as repeating a list, expanding a range or replacing text. Cue MUST NOT end with a crash or an empty response.

### CUE-227
Memory that a script no longer uses MUST NOT count toward `memory_bytes`. A loop that builds and drops a large value many times succeeds if each value fits.

### CUE-228
For a five-minute layered scene with dialogue, looped and ducked ambience and an effect near each end, `mix-check`, `render`, `render --stems`, `master` and `render program` MUST succeed.

### CUE-229
A script MUST be able to commit a three-minute layered scene with `set_layers` under the default script limits. The committed mix MUST equal the `master` stem rendered from the same draft.

### CUE-230
In a three-minute integrated scene, two short placed sounds at opposite ends MUST mix in commands and scripts just as they do side by side. The distance between sounds doesn't decide whether a mix succeeds.

### CUE-231
Mixing a scene MUST count only the audio it holds at one time toward the 128 MiB scratch limit. A scene that still needs more returns the existing limit error and leaves no output.

### CUE-232
When an MP3 states its encoder delay and padding, Cue MUST leave both out everywhere it reads the file. Frame zero is the first frame given to the encoder, and the frame count equals the original count.

### CUE-233
When an MP3 doesn't state its delay and padding, or states values that don't fit its length, Cue MUST decode the whole file as before and report both trim fields as null.

### CUE-234
Playback, mixes and renders of a source at another rate MUST keep tones up to 90% of half the lower rate within 0.5 dB, and MUST keep false tones at least 70 dB below a tone recorded at half of full scale.

### CUE-235
In compact 16 kHz playback, a tone at 9 kHz or higher in the source MUST be at least 70 dB below its original level.

### CUE-236
When conversion pushes a loud sample past the PCM16 range, Cue MUST use the nearest value in range. The sample never wraps to the opposite sign.

### CUE-237
Program checks and renders MUST report `loudness` for the finished stereo master, after gain, and for each chapter's part of that master. Check and render report the same values for the same inputs and settings.

### CUE-238
A render that reuses saved audio MUST report the same `loudness` as one that bypasses the cache.

### CUE-239
Loudness values MUST NOT block a check, render or publication, and MUST NOT change the audio.

### CUE-240
With a loudness target, the master MUST measure within 0.5 LU of the target and at or below the true peak ceiling, as its own `loudness` report shows. One gain applies to the whole program, so the balance between scenes stays the same except where a peak is reduced.

### CUE-241
If the target needs more than 6 dB of peak reduction, or the program is too short or quiet to measure, Cue MUST return `LOUDNESS_UNREACHABLE` and create no render. The message MUST state the loudest target that would work, or that the program can't be measured.

### CUE-242
Combining a loudness target with a gain or sample peak limit, giving a true peak without a target, a target outside -40 to -5, or a ceiling outside -9 to 0 MUST return `INVALID_MASTER_PROFILE`.

### CUE-243
The same inputs and target MUST give identical audio in a fresh process, in a script and in a cold check. Publishing records the target, and a different target is a different delivery.

### CUE-244
Cue MUST count temporary copies of collections and text together with their live inputs against memory_bytes, including intermediate slices and copies in comprehensions. If they exceed the limit even briefly, return LIMIT_EXCEEDED naming memory_bytes and commit nothing. A copy that fits MUST still work and released copies MUST be reusable within the budget.

### CUE-245
A script MUST be able to apply a listening reference and, with explicit generation permission and an eligible duration, a generation reference from an unchanged verified MP3 audition with encoder trim. Preserve the original digest and the trimmed audio. Missing generation permission MUST still give GENERATION_PERMISSION_REQUIRED and changed original bytes MUST still give STALE_AUDIO_SOURCE, leaving prior references intact.

### CUE-246
A qualified scene:ID passed to check MUST check that scene's recordings, including scene:program, with the same jobs, diagnostics and review actions as ordinary scene checks. Whenever Cue directs the caller to check the recordings of the scene named program, next_args MUST use scene:program. Bare check program MUST keep previewing the whole program, and check help must explain the two forms.

### CUE-247
Under default host limits, project.program.master with a reachable loudness target MUST produce the same digest and frame count as render program on a 45-second stereo program, including when peaks need reduction. The corresponding program check MUST match the render. Target processing MUST respect lowered scratch limits and fail with LIMIT_EXCEEDED without committing a partial result when the required working audio cannot fit.

### CUE-248
For hosted strings and bytes, concatenating an empty value or repeating once in either operand order MUST preserve the value without charging another full copy against the memory budget when storage is shared. Operations that allocate copies MUST remain subject to the memory limit.

### CUE-249
When rounding to tenths would place a compliant chapter true peak above the requested ceiling, program checks and render manifests MUST report enough precision to show the measured peak is within the ceiling. A chapter spanning the entire master MUST report the same true peak as the master.

### CUE-250
For compact and stereo listen playback, concatenating the decoded audio from successive next_args pages MUST give the same samples and frame count as converting the requested interval once, including splits at the byte budget or duration cap and nonintegral sample-rate ratios. Each page MUST still respect its byte budget.

### CUE-251
Under default host limits, project.program.master MUST complete a reachable 45-second stereo master with recurring peak reduction and multiple gain trials. Its frame count and digest MUST match render program with the same target. The delivered audio MUST satisfy the requested loudness tolerance and true peak ceiling.

### CUE-252
Without `--max-bytes` or `--out`, a command that plays audio MUST save each WAV and return its absolute `file://` URL in `audio_url`. The file holds the same audio as the inline response for that request. With `--max-bytes`, `listen` returns inline audio as before.

### CUE-253
`cue listen HANDLE` without `--out` MUST play the handle's excerpt in its selected format, in parts of at most 20 seconds of compact or 3500 ms of stereo audio. `next_args` continues until every frame has played. Optional times select part of the excerpt. Expired, stale and wrong-project handles fail as they do with `--out`.

### CUE-254
A playback file MUST stay available for at least one hour after Cue last returned it. Playing the same audio again returns the same URL. Later playback deletes files past their hour. Cue never deletes a file written with `--out`.

### CUE-255
Cue MUST save playback in its user cache directory, readable only by the user. If that directory is unavailable, use a private directory under the system's temporary directory. If neither works, fail with `PLAYBACK_STORE_FAILED` and recommend setting `XDG_CACHE_HOME`.

### CUE-256
`cue mcp` MUST complete MCP initialization, list the `listen` tool with a description and input schema, and answer calls until its input closes. Stdout carries only protocol messages. A failed call leaves the server ready for the next one.

### CUE-257
A successful call MUST return the command's JSON result as text, followed by one `audio/wav` content item for each `audio_url` in the result, in the same order. Each item holds exactly the WAV at that URL. A result without `audio_url` returns text alone.

### CUE-258
The text MUST match what the same command prints. A command failure returns a tool error with the command's error JSON. The tool accepts returned `next_args` and `listen_args` unchanged, and treats `--out <path>` with that literal placeholder as absent.

### CUE-259
The tool MUST refuse other commands, `review --heard`, `--max-bytes` and any `--out` with a real path. It fails with `MCP_PLAYBACK_ONLY`, names the `cue` command to run instead, and changes nothing. No call through the tool changes a project's revision or records that anyone listened.

### CUE-260
Under consultative policy, a command or script MUST refuse with `RUN_AUTHORITY_REQUIRED`, and change nothing, when it would do any of these without the producer's choice: change a recorded scene's document, a voice card it uses, its spoken readings or its strategy, replace its selected recording, or retire it. One edit that affects several recorded scenes needs a choice covering each of them.

### CUE-261
The producer's choice is a current `revise` decision recorded with `--actor producer`. On `scene:ID` it MUST cover any edit to that scene. On `script:ID` it covers that scene's document and spoken readings. On `voice:ID` it covers that voice card in every scene. An agent's decision never counts. A decision stops counting once an edit changes what it was recorded against.

### CUE-262
A producer's `regenerate` choice on an issue MUST also cover selecting its replacement recording, and switching back to the original, without a separate `revise` decision. Selecting any other recording, or editing the scene's document or voice cards for the retake, still needs one.

### CUE-263
Under consultative policy, commands and scripts MUST save these without a producer choice: edits to a scene with no selected recording, new scenes, voice cards and sounds, brief and title edits, voice cards that no recorded scene uses, the first recording selected for a job, and restoring a retired scene.

### CUE-264
`scene.script.document()` MUST return the scene's current document, including staged edits, in the shape `cue import scene` accepts. Saving it as JSON and importing it changes nothing. Changing the returned dict has no effect until the script passes it to `set_document`.

### CUE-265
`scene.set_document(document)` MUST replace the scene's whole document. Applying it saves the same scene as `cue import scene` with the same JSON. Later reads, the preview's impact and other staged edits in the run use the new document. An identical document stages no change.

### CUE-266
`set_document` MUST accept and refuse the same documents as `cue import scene`, with the same error code and the offending cue or field named. It also accepts voices added earlier in the run. A refused document or a retired scene fails the run and saves nothing.

### CUE-267
With the default limits, a script MUST be able to finish a loop of 50,000 passes in which each pass looks up a dictionary value, compares it with the loop counter and adds two whole numbers.

### CUE-268
By default, a script MUST have 15 seconds to finish, and `cue api limits` MUST report that as `time_ms`.

### CUE-269
A command that finds the project catalog in use MUST keep trying for longer than the default script time limit before it returns `CATALOG_BUSY`. If the catalog becomes free in that time, the command succeeds.

### CUE-270
Seed requests from `integrated-scene@2` and `layered-scene@2` MUST ask OpenRouter for the supplier `seed`. So do casting auditions and line tests when the project's strategy has no Seed route to use. Apart from the supplier, version 2 sends what version 1 sends.

### CUE-271
An imported strategy MUST be able to name `seed` or `bytedance` as the supplier for Seed on OpenRouter. On fal, `seed` is still invalid.

### CUE-272
Moving a project from version 1 to version 2 MUST mark only recordings from a Seed route as changed. Layered dialogue stays unchanged, and every selected take stays selected. A project that stays on version 1 keeps its request digests, matching recordings and approvals.

### CUE-273
The `limitations` text of `integrated-scene@1` and `layered-scene@1` MUST say that OpenRouter no longer accepts their Seed supplier and name the version to use instead. An estimate row for a Seed job that asks OpenRouter for `bytedance` MUST give the same warning in `guidance`, including for a custom strategy. The job can still be quoted.

### CUE-274
When OpenRouter rejects an order and gives a reason, `submit` MUST return it as `error.failure_reason`. It stays apart from Cue's own message and hint, which keep the same meaning. The error code, hold and job status don't depend on it.

### CUE-275
The job MUST keep that reason across restarts and after its charge is settled. `show JOB`, `jobs` and `project.jobs()` report it as `failure_reason`, next to `failure_code` and `http_status`.

### CUE-276
When there is no reason, Cue MUST leave `failure_reason` out. This includes failed jobs from before this change, which stay readable with their other details.

### CUE-277
When an integrated scene has more speaking voices than its provider accepts, `estimate SCENE` and `production.quote` MUST report the job as `blocked`, issue no quote and leave the job out of the new totals. The reason names the provider, its limit, the number of speaking voices and each voice. `estimate SCENE` does this before any reference is attached.

### CUE-278
`estimate --script` MUST list every such scene in `blocked_scenes` with the same facts, count its job as unknown and withhold the total. Drafts are included.

### CUE-279
The count MUST include each speaking voice once, however many lines it has. The limit is three for Seed on OpenRouter and six for Seed on fal. Layered dialogue has no such limit. Cue never drops, merges or reorders voices to fit.

### CUE-280
The limit MUST NOT hide work that already exists. A job with a matching recording is still reused, and one with an unsettled order is still `pending`. `plan`, `prompts` and `compile` without `--wire` still work for the scene.

### CUE-281
Submitting a quote issued before this check MUST fail with `INVALID_WIRE_REFERENCES`, without a request or a hold. `compile --wire` returns the same error. Its message and hint give the limit of the provider in use and suggest splitting the scene or choosing another strategy.

### CUE-282
The `reference_requirements` text of every built-in integrated strategy MUST state how many speaking voices one scene can have.

### CUE-283
After a completed lookup finds no usable cost, `next_args` for that job MUST lead to `charge JOB <micros> --reason <verification reason>`. This applies to the failed `sync-cost`, `show JOB`, `next`, `status` and hosted billing summaries. The placeholders stay unfilled, and Cue never suggests an amount or treats the missing record as zero.

### CUE-284
The guidance from `next` for such a job MUST also say that `sync-cost JOB` can check again. `sync-cost --pending` still includes the job, and a later lookup that finds the cost settles it. The hold stays until one of the two settles it.

### CUE-285
Before any completed lookup, or when the latest one failed on authentication or connection, `next_args` for a job with a generation ID MUST still lead to `sync-cost JOB`.

### CUE-286
When a provider rejects an order with an HTTP error, `next_args` from `submit` MUST lead to billing for that job, not to `recover`. The hint says that there is no recording to recover and that the hold stays until the charge is settled. An order with an uncertain outcome still leads to `recover`.

### CUE-287
`charge --external` MUST add the reported amount to the project's confirmed spending. It returns the recorded charge and the resulting budget, and needs no recording, quote, grant or existing budget. It contacts no provider and leaves the content revision unchanged. Zero is a valid amount.

### CUE-288
Each provider and generation ID MUST count once, across restarts and concurrent commands. Reporting it again with the same amount succeeds, adds nothing and returns the charge with its first reason. A different amount fails with `CHARGE_CONFLICT`, and the first charge stays.

### CUE-289
When the generation ID belongs to one of the project's own jobs, `charge --external` MUST fail with `CHARGE_BELONGS_TO_JOB`, name the job and record nothing. This applies whether or not that job is settled. The hint leads to that job and its normal settlement.

### CUE-290
`confirmed_micros` MUST include outside charges, and `external_micros` gives their part of it. `budget`, `next`, `status`, `project.budget()`, the delivery audit, new grants and `submit` all use this total. With a limit of 4,000,000, outside charges of 2,668,600 and one hold of 39,375, 1,292,025 is available. Outside charges have no hold and don't add to `overrun_micros`. When they pass the limit, nothing is available.

### CUE-291
`jobs` and the delivery audit MUST list each outside charge in `external_charges` with its `provider`, `generation_id`, `charge_micros` and `reason`, in the order recorded. They are not jobs, so `jobs` entries, pending counts and `sync-cost --pending` don't include them.

### CUE-292
Recording an outside charge MUST NOT create a grant, a receipt or permission for any order. Importing a take or a receipt still records no charge.

### CUE-293
When there are more than 10 approvals, `next` MUST return 10 of them in `approvals`. With 10 or fewer, it returns all of them in the same order as `status`. Each entry has the same fields as in `status`.

### CUE-294
When there are approvals, `approval_summary` MUST give their `total`, how many were `omitted`, and the number in each state under `states`. The counts cover the full list. When any are omitted, `show_args` is a command that returns the full list for the same project.

### CUE-295
When `next` leaves approvals out, it MUST choose in this order: the one its own `next_args` leads to, requested revisions, approvals that have gone stale, pending ones that can be decided now, pending ones that are blocked, then approved ones. Within each group they keep the order from `status`.

### CUE-296
Leaving approvals out MUST NOT change anything else in `next`, including `next_args`, `actor`, `reason`, `open_categories`, billing, open issues and the playable delivery.

### CUE-297
`export take:ID PATH` MUST write the exact original bytes of that take to a new file, in the format it was recorded in. Any retained take works, including one that isn't selected or whose scene is retired. The result gives the `ref`, `path`, `format` and `digest`. The digest is the one that `show take:ID` reports.

### CUE-298
Exporting a take MUST NOT contact a provider or change the project. It works in a moved project that no longer has the file the take was imported from.

### CUE-299
When the retained recording is missing or altered, the export MUST fail with `STALE_AUDIO_SOURCE` and name the take. An unknown take fails with `TAKE_NOT_FOUND`. An existing destination fails with `EXPORT_EXISTS` and stays as it was. None of these leaves a new file behind.

### CUE-300
Root help MUST include `automation` before its list of commands. It tells someone automating a production to try Cue's built-in Starlark scripting before writing a separate program. It says what a script can do, that `run` previews by default and `--apply` commits, and that a script can't place an order, grant spending or permission, or approve work.

### CUE-301
Its `examples` MUST include a complete read-only query over all scenes, the commands that list script operations and ready-made examples, and one run of a built-in recipe. The query works as written in any project. The reference commands work outside a project.

### CUE-302
`examples.assembly` MUST contain one script that cuts scene `01` and joins the cut with a fade, lowers the level of scene `02`, places the sound `bell` twice in the program with one strike running across the change from scene `01` to `02`, and masters the program to a loudness target and true peak limit. It auditions the cut before and after, and the bell across the chapter change. It says what synthetic recordings it needs.

### CUE-303
`cue help assemble` MUST list, in order, the commands to preview the script, apply it, check the program with the same loudness and true peak settings, render it, export the WAV and check the saved master with a cold audit. In a project with the documented recordings, each command works when the exported reference and file path are filled in. No step needs a provider, a key, a grant or an approval.

### CUE-304
The master that the preview reports, the checked program, the render and the exported WAV MUST have the same digest. Applying the script again under a new key changes nothing. The original takes and their selection stay as they were.

### CUE-305
The guide MUST say that publishing and the producer's acceptance are separate steps that it doesn't perform. It also explains that lowering speech or music separately needs a layered scene, because an integrated recording is a single mix.

### CUE-306
`cue help workflows`, `cue help program` and `cue api Program` MUST each name `cue help assemble` or `cue api examples.assembly`. `cue api all` lists the example once.

### CUE-307
When a casting audition or line test asks OpenRouter for the Seed supplier `bytedance`, its quote MUST say in `guidance` that OpenRouter no longer accepts that supplier and name the strategy to use for new orders. This applies to `cast`, `test-line`, `production.quote` and `show QUOTE`. The sample can still be quoted.

### CUE-308
Every warning about the `bytedance` supplier MUST name the version 2 strategy with the same layout as the project's strategy. That is `layered-scene@2` for a layered project and `integrated-scene@2` for an integrated one, including for a custom strategy. It never names the other layout. A quote that asks for `seed` or uses fal has no such warning.

### CUE-309
When a job gets a generation ID or fal request ID that was already reported as an outside charge from the same provider, that order MUST count only as the job. The outside charge leaves `confirmed_micros`, `external_micros` and `external_charges`. This applies however the job got the ID, including from the provider's response or `recover`, and in every place that shows the budget or the list. Other outside charges stay as they are.

### CUE-310
A reported outside amount MUST NOT settle the job or change its hold. The job is settled in the usual way, through `sync-cost` or `charge JOB`. Its own charge is then the only one counted, even if the amount differs from the one reported.

### CUE-311
While one of these commands decodes, mixes, masters or measures audio, other commands MUST be able to read and change the project without waiting for that audio work. They return the same results as when nothing else is running.

### CUE-312
A recording that a provider delivers during that work MUST be saved with the job as usual. The submission succeeds with one request and one hold, and needs no `recover`.

### CUE-313
Each of these commands MUST use the project as it was when the command started reading. Its `revision`, inputs, audio and findings all describe that revision, even if another command commits a change before it finishes. A render that finishes after such a change is saved, and is reported as stale by the same rules as any older render.

### CUE-314
When one of these commands succeeds or returns an error, it MUST leave no temporary copy of project data behind. Any copy it makes while running is readable only by the user.

### CUE-315
`review REF --withdraw OBSERVATION --reason TEXT` MUST stop that report from counting as listening. Coverage in `status`, `next`, `check`, the delivery audit and scripts is then what the remaining reports for the same audio give. If two reports overlap, the part covered by the other one still counts. `next` can lead to the interval again.

### CUE-316
`history REF` MUST keep a withdrawn report in its place with its original interval, actor and note, and add `withdrawn_reason`. Reports that count have no such field. This holds across restarts and in saved copies.

### CUE-317
Every heard report MUST have an `id` that is unique in the project and doesn't change, including reports made before this change.

### CUE-318
An unknown report, or one that belongs to another `REF`, MUST fail with `OBSERVATION_NOT_FOUND`. A blank reason fails with `WITHDRAWAL_REASON_REQUIRED`. Withdrawing a report again succeeds, changes nothing and returns the first reason. No failure changes coverage or history.

### CUE-319
Withdrawing a report MUST NOT change the content revision, a decision, an approval, an issue or any other report. The same interval can be reported again after it is heard.

### CUE-320
Help for `review` and the guidance on review pages MUST say to report only the intervals that were played and heard, that a passed check or an exported file is not evidence of listening, and how to withdraw a wrong report.

### CUE-321
`terms --find TERM` and the preview and result of `terms --set TERM READING` and `terms --remove TERM` MUST list every other spelling of the whole term in active dialogue that differs only in upper and lower case. Drafts are included and retired scenes are not. Spellings and lines are in script order, and the list is empty when there are none.

### CUE-322
An entry MUST give the `reading` that the glossary has for exactly that spelling, and leave the field out when there is none. In the preview from `--set`, `guidance` says how many spellings have no reading and that each needs its own `terms --set`.

### CUE-323
Listing a spelling MUST NOT change it. Readings still match case, so a reading for `us` doesn't change `US`. Cue doesn't suggest a reading for a listed spelling. `matches`, `changes`, `impact` and compiled requests are the same as without the list.

### CUE-324
A listed spelling MUST be a whole word or phrase by the same rules as a reading, including next to punctuation and at the start of a line. Part of a longer word is not listed, and neither is a plural or other form of the word.

### CUE-325
`cue version` and `cue --version` MUST print one JSON object with `product`, `version`, `build`, `os` and `arch`, and exit with status zero. They include `commit` when the program has one recorded.

### CUE-326
These values MUST come only from the program itself. `build` is `release` when the program was built from an unmodified stable release tag, and `development` for anything else. When the program has no version recorded, `version` is `unknown`. The current directory, its Git repository and the network have no effect.

### CUE-327
Both forms MUST work outside a project, in a broken project, and without a key, a network or a writable directory. They change no files. Any extra argument fails with `USAGE`.

### CUE-328
Root help MUST list `version`. `cue help version` says how to find which `cue` the shell runs, that `product` tells it apart from the CUE language, and that the version doesn't show whether a newer release exists.

### CUE-329
With a voice card and a strategy, `cast --voice ID --line TEXT` MUST return a quote in a project that has no scenes. The word limit, duration warnings, glossary readings, price, routing and expiry are those of a scene audition. The model receives the same request as for a scene cue with the same words and direction. `line` is the text as given and `spoken_line` is the text after glossary readings.

### CUE-330
A role audition MUST be ordered, recovered, imported and settled with the commands and authorization that a scene audition uses. A matching pending or delivered audition is reused under the same rules, without another request or hold. The result is a playable take.

### CUE-331
An explicit `--direction` MUST govern the audition whatever the voice card says, then or later. Without it, a quote goes stale when the card's direction changes, and names the command that quotes it again. A blank direction or line fails with `INVALID_AUDITION_LINE`, and an unknown voice with `VOICE_NOT_FOUND`.

### CUE-332
`cast --voice ID` MUST list every audition ordered or imported for that role from a `--voice` quote, oldest first, with its job, state, exact line, direction and next action. Pending, failed and playable auditions can be told apart, and playable ones name their take. The list is the same after a restart, and later changes to the voice card, glossary or scenes don't alter the recorded text.

### CUE-333
Role auditions MUST NOT add or change a scene, cue or scene history, and don't count toward readiness, the script forecast, the program or a delivery. Their holds and charges count in the budget and are listed by `jobs`.

### CUE-334
A playable role audition MUST work with `cast-reference` and `reference` under the existing rules for scene auditions. Quoting, ordering, listing or listening to one never grants permission to use it for generation.

### CUE-335
A saved copy of a project MUST keep its role auditions, with their audio, receipts and charges, as it keeps scene auditions.

### CUE-336
`estimate --remaining` MUST list each recording job of the covered scenes once, with the action that `estimate SCENE` gives it: `record`, `reuse`, `duplicate`, `pending`, `blocked` or `unpriced`. The one difference is that an exact request which an earlier scene in the list will record is a `duplicate`. Drafts are covered as `blocked`. Retired scenes are left out.

### CUE-337
`new_estimate_micros` and `new_reserve_micros` MUST count only the jobs whose action is `record`. `unpriced_jobs` counts jobs that would be new work but have no price, so that the totals aren't taken for the full cost. `fits_budget` is true only if there are no unpriced jobs, no unsettled costs without a hold, and `new_reserve_micros` is within the available budget.

### CUE-338
Jobs stopped for the same reason MUST appear under one entry in `blockers`, in program order. A missing generation reference for one voice is one entry, however many scenes use that voice. Different voices are different reasons.

### CUE-339
The command MUST NOT issue a quote, reserve money, contact a provider, or change the project. It needs no credentials. While it checks retained audio, other commands can read and change the project without waiting for it, and its result describes the revision it reports.

### CUE-340
`next_args` MUST lead to `estimate` for the first scene with a job to record. If there is none, it leads to the first pending job, and otherwise to `next`.

### CUE-341
An unknown scene MUST fail with the same error as in `estimate SCENE`, and so must a retired one. A scene given twice is covered once. No failure returns a partial plan.

### CUE-342
A program placement with `anchor: "finish"` MUST start `offset_ms` after the end of its chapter, or before it if the offset is negative. The end is the chapter's `end_frame` in the manifest, including when the next chapter overlaps it. Program placements, gaps and the master don't move it. A sound that ends after the last chapter extends the program, as it does today.

### CUE-343
When a gap, an overlap, the order or the length of a chapter changes, a placement anchored to a finish MUST keep its offset from that chapter's end. If the chapter's own dry audio changed, the placement needs a current dry pin first, as one anchored to a start does.

### CUE-344
Without `anchor`, or with `"start"`, a chapter placement MUST behave as before. Saved edits keep their digests, renders, reviews and approvals, and an edit read back has `anchor` only if the placement uses `"finish"`.

### CUE-345
Another value for `anchor`, or `anchor` together with `at_ms`, MUST fail with `INVALID_PLACEMENT`. So does an offset that starts the sound before the program does. The saved edit is unchanged.

### CUE-346
`cue api Program` and `cue help assemble` MUST explain how to place a closing sound after the last scene with `anchor: "finish"`.

### CUE-347
`cue api Program.set_edit` MUST list every field that a program placement and a transition accept, with units, and say which are required. It says that `at_ms` is an absolute time and that `chapter` with a signed `offset_ms` counts from the chapter's start. Its example places one sound that leads into a chapter and is runnable in a project with the documented recordings.

### CUE-348
The same help MUST say that a dry pin is the chapter's `dry_digest` from `cue program --check`, and that a scene edit has to be applied before its new digest can be read there.

### CUE-349
`cue help program` MUST say that a JSON plan sets only the gaps, and that scene levels, fades, music and a closing sound go into a script. It names `cue help assemble` in the same place.

### CUE-350
When a JSON plan contains a key that only a script can set, or an unknown key, the hint of `INVALID_PROGRAM_PLAN` MUST name the plan's two fields and `cue help assemble`. When a placement in a program edit is rejected, the hint of `INVALID_PLACEMENT` names `cue api Program.set_edit`. A rejected scene placement still names `cue api Scene.place`.

### CUE-351
`cue help assemble` MUST mention music under a scene change, a closing sound that extends the program past the last scene, and a silent tail, and say how each is done. For a silent tail, the closing sound's file ends in silence.

### CUE-352
When `next` leads to the first program render, its `task` MUST say to add any scene levels, fades and music first, and `learn` includes `assemble`. `next_args` stays the same.

### CUE-353
`cue help status` and `cue api project.status` MUST each give one `cue eval` example that returns the scenes that aren't recorded yet, the budget and the jobs whose charge is unsettled. It works as written in any project, returns empty lists when there is nothing to report, and its output doesn't grow with finished scenes or settled jobs.

### CUE-354
For a usable selected take, `check SCENE` MUST compare the pause that ends the scene with the sound left after the last audible event in the take. A scene ends in a pause if no dialogue, effect or ambience cue follows its last pause. Pauses in a row are added together, and `cue` names the first. Layered scenes, other scenes, and missing or damaged takes have no `final_pause`.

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

### CUE-360
`project_bytes` MUST be the total size of the files in the selected project's `.cue` directory, and the parts in `usage` MUST add up to it. Every part is present, with zero if it is empty. A file that is stored under two names on disk is counted once. The total is a measurement at that moment, and a file that disappears while it is being measured doesn't make the command fail.

### CUE-361
Each file MUST be counted in one part. `playback` holds review pages and saved auditions, `recovery` holds the shared recovery objects, and `render_cache` holds what `cache --clear` can remove. A file that Cue doesn't recognize is counted under `other` and never described as safe to delete.

### CUE-362
`guidance` MUST say that `logical_bytes` and `distinct_objects` cover only audio enrolled by saved copies, and that zero there doesn't mean the project is empty. It says that saved copies, and files exported elsewhere, aren't part of `project_bytes`. If `render_cache` isn't empty, it names `cache --clear` as the way to free that space. `cue help storage` explains the same difference.

### CUE-363
`storage` MUST NOT change, create or remove a file, follow a symbolic link, or read outside the selected project's own data to compute these totals.

### CUE-364
A scene's `estimated_ms` MUST be the length that its performance job is priced by. It covers spoken words, pauses and effects, and doesn't change when the scene is recorded. `runtime.estimated_ms` is the sum over active scenes, including drafts. Retired scenes are left out.

### CUE-365
A scene's `recorded_ms` MUST be the length that the scene has in the program. For an integrated scene, that is the length of its edit if it has one, otherwise of its selected take, and it is longer if a placed sound plays past that end. A layered scene has none until a layered mix is committed, and then it is the length of that mix. `runtime.current_ms` uses `recorded_ms` where there is one and `estimated_ms` for the other scenes.

### CUE-366
A scene whose length can't be estimated and isn't recorded MUST count in `unknown_scenes` and have no `estimated_ms`. This includes a layered scene that is priced by its text and a scene with missing direction. While there is one, `estimated_ms` or `current_ms` in `runtime` is left out if that scene is missing from it, so a partial sum isn't taken for the whole.

### CUE-367
`runtime` MUST count drafts in `draft_scenes`, and `cue help estimate` MUST say that the total covers the script written so far, not the rest of the story. It says that gaps are reported separately, that overlaps and program sounds aren't included, and that `cue check program` gives the exact length once every scene is recorded.

### CUE-368
Prices, holds, blocked scenes and their totals in `estimate --script` MUST stay the same. The command still works offline, needs no credentials, and doesn't decode audio for the runtime.

### CUE-369

`storage --verify` MUST check the retained audio of the selected project against its recorded digest. This covers every take, sound, listening sample, generation reference, saved scene edit and saved scene mix, and every recording received for a paid order. It includes audio that the program doesn't use, such as unselected takes and retired scenes. It works offline, in a moved project and in one that has never been saved as a copy.

### CUE-370

Each entry in `problems` MUST name every reference that uses the file. `path` is relative to the project root. `integrity` is `missing` when the file is absent and `corrupt` when its bytes differ from the digest or can't be read. A file that several references share is checked and listed once. The list is empty when everything matches.

### CUE-371

One damaged file MUST NOT stop the check or hide another. As with damaged recovery objects, the command still succeeds and reports what it found. It doesn't change, create or remove a file.

### CUE-372

`guidance` MUST say to put the exact original bytes back at `path`, from a backup or another copy of the project. When a verified recovery object has the same digest, it also names `storage --export`, which writes that object to a new file to copy from. After the file is restored, the entry is gone from the next check.

### CUE-373

`cue help storage` MUST say what `originals` covers. It leaves out program renders and private auditions. It also says that a project doesn't need the file at a take's `source_path` once the take is imported. `cue help check` says that `--audit` covers only what the saved program uses, and names `storage --verify` for the rest.

### CUE-374

`cue help workflows` MUST say that a task covering many scenes, or one that will be repeated, can be a script. It names `cue eval` for questions, `cue run` for previews and edits, and `cue api` for the operations. It says that a script can't place an order, grant spending or permission, or approve work.

### CUE-375

`cue help review` and `cue help listen` MUST each name `cue run @builtin/review-joins --arg scene=01` as the way to hear every join in a scene's saved edit. They say that it needs a scene with a saved edit, and that it plays nothing when that edit has no joins.

### CUE-376

`cue api recipes` MUST list every built-in recipe in `builtin`, inside and outside a project. `recipes` still holds only the recipes that the project has registered.

### CUE-377

When no project is found and `--project` isn't given, `cue api recipes` and `cue api libraries` MUST succeed with an empty `recipes` or `libraries` list. `guidance` says that these belong to a project and how to list them for one. With `--project`, or in a project that can't be opened, both fail as they do now.

### CUE-378
An integrated scene with no selected take MUST have no `recorded_ms`, even if sounds are placed in it. It isn't counted in `recorded_scenes`, and `runtime.current_ms` uses its `estimated_ms`.

### CUE-379
When another take is selected for an integrated scene, `recorded_ms` MUST follow that take. The length of a mix made with the earlier take doesn't count. A sound that is anchored to the earlier take isn't counted until it is placed again, and `estimate --script` still succeeds.

### CUE-380
Music cues MUST NOT affect `final_pause`, wherever they are in the scene. The report is the same as for the scene without them. Pauses with only music between them count as pauses in a row, and a line followed only by music and pauses is still the last sound in the scene.

### CUE-381
A directory in `.cue` that is removed while `storage` measures it MUST NOT make the command fail, even if `storage` has already opened it. The files that are gone aren't counted, and `usage` still adds up to `project_bytes`.

## Decisions

- production-root: `init` accepts an existing empty directory and creates missing parent directories. Marker format version 1 stores opaque project and revision IDs.

- production-root: The `init` response gives a `next` invocation using the caller's destination path. At source intake, `next` describes the story import task in prose.

- story-catalog: Source digests use lowercase SHA-256 over the original bytes. Import returns `ref` and `digest`, show returns `text` and `digest`, and status exposes a `sources` array with a `ref` for each summary.

- story-catalog: When several sources are available, `next` starts with the first imported source and asks for a working title for its adaptation. It directs the caller to share adaptation intent in the producer conversation.

- producer-interview: Ask required questions in the order listed in Interface. `answer` returns an `answers` object keyed by field, and `answer` and `setup --preview` expose unresolved required questions in `remaining` as objects with `field` and `question`.

- producer-interview: `next` reports the effective mode in `policy` and its practical scope in `authority`. After a change it also reports the immediately preceding mode in `prior_policy` and the producer's rationale in `reason`.

- producer-interview: `setup --preview` and `show brief` return Markdown in `text`. `show brief` exposes the frozen brief's version in `brief_revision`, and the opening draft is discoverable in `status.scenes` by `ref` and readable with `show scene:01`, which exposes its `ref`, `source`, and `draft` status.

- producer-interview: Answers may be recorded before the first source import. Repeating the same answers reuses the current content revision.

- producer-interview: Subsequent creative answers appear in previews. The original frozen Markdown remains available through `show brief` and `next` reports the live policy.

- voice-cards: Voice imports and `show voice:ID` return the stable `ref` and the card's `voice_revision` alongside the project's `revision`. The show response exposes the card fields at the top level.

- voice-cards: `status.voices` lists summaries in import order with `ref` and `voice_revision`. Full direction is available through `show voice:ID`.

- voice-cards: A new card may include `--base`. When supplied, it must match the current project revision. A card's `voice_revision` is the project revision that last changed that card.

- voice-cards: Card fields use exact JSON keys and string values. Duplicate keys are invalid. Omitted and empty optional strings represent the same card content.

- scene-book: `show scene:ID` exposes the scene document fields alongside `ref`. `status.scenes` lists active scene summaries in playback order and `status.retired_scenes` lists retired scene summaries.

- scene-book: Scene base checks use the current project content revision. A stale base returns `STALE_SCENE_BASE` for imports and membership changes.

- scene-book: Unresolved voice diagnostics name the voice identifier in `error.subject`. Duplicate cues, extra turns, and missing deliveries name the affected cue there.

- scene-book: Scene context includes ordered timed cues in `cues` and used voice cards in `voices`. It identifies the selected strategy by its versioned name.

- scene-book: Scene context exposes recorded pronunciations in `pronunciations` as objects with `term` and `reading` fields.

- scene-book: Scene reads expose chronological membership events in `history`. Each event records the `action` (`retire` or `restore`), resulting `revision`, and supplied `reason`.

- scene-book: An imported draft may omit its source. If a scene already occupies `01` when setup first freezes the brief, setup preserves that scene.

- scene-book: An import with the current base reuses the current revision when the scene document is identical.

- scene-book: Scene context uses the strategy captured when setup froze the brief. Voice cards appear in order of first use.

- document-exchange: Export returns the current project content `revision` as the value to pass to `--base`, including after an unrelated edit. A brief's `brief_revision` identifies its Markdown version for historical reads.

- document-exchange: `history brief` reports replacements in chronological order in `history`, with each replacement carrying `old_revision` and `new_revision` for the brief versions.

- document-exchange: Brief imports preserve nonblank UTF-8 Markdown verbatim, including line endings, and reject embedded NUL bytes.

- document-exchange: Reimporting identical Markdown at the current base reuses the project and brief revisions.

- document-exchange: Export requires an existing destination directory. Direct paths and the standard macOS `/tmp` and `/var` aliases are accepted.

- workflow-help: When a draft has dialogue and delivery direction but still needs its first voice card, the casting action is `import voice`. The director assigns the imported voice in the scene document.

- workflow-help: `status SCENE` accepts a bare scene ID and reports that scene's readiness and blockers from the same committed state as project status.

- workflow-help: When an uncast draft can use an existing voice card, `next` offers to export a working copy for assignment. It also offers export when the document only needs to be marked ready.

- audio-probe: The probe JSON reports `sample_rate` in Hz and uses `channels`, `frames`, `duration_ms`, `digest`, `peak`, and `downmixed_peak` as its other measurement keys. Mono MP3 reports one channel even if the decoder expands it internally.

- audio-probe: Peaks are linear amplitudes relative to full scale, with PCM16 samples scaled by 32768. The stereo downmix peak is taken after averaging each frame's signed samples with equal weights.

- audio-probe: Each of the five failure categories in CUE-022 has its own `error.code`. A WAV whose declared PCM bytes are missing is truncated, while a complete data chunk ending mid-frame has a partial final frame.

- audio-probe: Probe recognizes WAV and MP3 by content. A `.mp3` file with an unrecognizable header is reported as undecodable, and an MP3 stream that changes sample rate or channel count is rejected because the result describes a single format.

- listening-bridge: Listen results report the source file byte hash as `digest`, the source clock as `source_sample_rate`, and the half-open source interval as `start_frame` and `end_frame`. Each millisecond boundary selects the first source frame at or after that time, with rounded-up EOF resolving to the exact last frame boundary. Report `duration_ms` rounded up from the actual frame count.

- listening-bridge: Compact playback reports `mix_method` as `mono`, `average`, `left`, or `right`. Treat an average within half a PCM16 sample of silence as canceled when the stereo signal is active, and select the channel with the stronger peak in the source interval. Either channel may be selected on a tie.

- listening-bridge: Stereo parts are numbered from 1 within the requested range, and omitting `--part` starts at part 1. Without a byte budget, stereo parts span 3500 ms each except for the final part.

- listening-bridge: An inline response with a remaining tail gives a runnable `next_args` continuation. If a budgeted result returns only a handle, `next_args` retrieves the reported range, with `<path>` as the placeholder if it writes a fresh WAV. Use `AUDIO_RESPONSE_TOO_LARGE` when the limit cannot fit a recoverable response.

- listening-bridge: Stereo playback uses 48 kHz PCM16 and duplicates mono into both channels. A part cap that falls between source frames rounds down to a whole frame.

- listening-bridge: Compact clips are also addressable with `--part`. When `--out` saves a part with audio remaining, `next_args` continues inline. When an inline byte budget shortens a part, `next_args` starts a new requested range at the exact cut and retains the budget.

- playback-handles: A standalone budget fallback returns an opaque `audio:` reference in `handle`, an `expires_at` Unix timestamp in integer milliseconds, and `next_args` that fetch the selected playback interval by handle into a fresh WAV using `<path>` as the destination placeholder. A handle expires when the supplied clock reaches `expires_at`.

- playback-handles: `show HANDLE` reports the file-byte SHA-256 as `digest`, the standalone `source` stage as `stage`, the source-clock start as `time_origin_ms`, the selected interval's rounded-up `duration_ms`, and the original `expires_at`. Handle export inherits the playback format, defaults to the entire selected interval, and interprets supplied half-open times relative to the start of that interval.

- playback-handles: Standalone file handles refer to unfrozen source bytes. Retrieval uses `AUDIO_HANDLE_EXPIRED` with guidance to obtain a new handle and `STALE_AUDIO_SOURCE` with guidance to restore the original source or select the intended file again. Malformed `audio:` references return `INVALID_AUDIO_HANDLE`.

- playback-handles: Standalone handles expire one hour after issuance and resolve through the same user cache on later invocations. An absolute `XDG_CACHE_HOME` overrides the platform's usual user cache directory.

- playback-handles: When a handle covers one part of a longer listen request, exporting the whole excerpt returns the original continuation.

- recording-ingest: Take import and show expose `ref` as `take:ID`, `scene` as `scene:ID`, the bare `job`, `origin: "imported"`, the absolute incoming `source_path`, and the detected `format` (`wav` or `mp3`). They use the probe field names for technical measurements and leave provider, request, receipt, and cost fields absent or null. Invalid recordings reuse the probe diagnostics.

- recording-ingest: Listen accepts a project-scoped `take:ID` in the existing file argument position, with the same window and format options. Playback resolves the retained source by its take identity and reports the original byte digest and source frame interval.

- recording-ingest: The integrated strategy requires `performance` for the complete recording. The layered strategy requires `performance` and one recording for each `sfx`, `ambience`, and `music` cue. When both dialogue and sound jobs are missing in a scene, `next` offers `performance` first.

- recording-ingest: Check reports `scene` and a `jobs` array even when a scene's audio fails verification. Each entry has `job`, `status` (`missing_selection`, `failed_digest`, `failed_decode`, or `usable`), and `take` when a raw take is selected. If a stored file cannot decode and also differs from the recorded digest, report `failed_decode`.

- recording-ingest: Retrying a take ID with the same scene, job, and original bytes returns its existing metadata and the current project revision. The first source path remains the take's provenance.

- recording-ingest: Recording jobs use the strategy frozen by setup. A layered sound cue named `performance` must be renamed to give the dialogue and the isolated sound distinct job IDs.

- recording-ingest: An unavailable or unreadable original reports `failed_digest`. After every active recording job has a selection, `next` offers `check` for the first scene in playback order.

- voice-samples: `compare VOICE` returns `ref`, the card's `character` and `fish_id` when present, and an ordered `clips` array. Each short listening clip has a distinct `label`, the incoming file's `source_digest`, and a playable WAV `audio_url`.

- voice-samples: `show voice:ID` reports a single nullable `generation_reference`. An eligible reference reports the absolute incoming `source_path`, original-byte `source_digest`, stored WAV `digest`, and `duration_ms` rounded up from the whole take. The stored attachment uses 48 kHz stereo PCM16 and a repeat attachment of the same bytes produces the same WAV digest.

- voice-samples: `show voice:ID` exposes recorded withdrawals in `generation_withdrawals` with the resulting project `revision`, producer `reason`, and previous attachment metadata in `reference`. Sample permissions advance the project revision when changed and preserve the voice card's document revision.

- voice-samples: An attachment without `--permit-generation` for generation returns `GENERATION_PERMISSION_REQUIRED`. Withdrawal at an outdated project revision returns `STALE_REFERENCE_BASE`. Audio decode errors reuse probe diagnostics and silence returns `SILENT_AUDIO`.

- voice-samples: Comparisons play the first 3500 ms of each retained local sample in compact mono, labeled with its attachment order and source filename. A voice with no listening samples returns an empty clips array.

- voice-samples: Reattaching the same listening bytes to a voice keeps their original position and provenance. Repeating an active generation attachment with identical provenance reuses the project revision, while attaching after a withdrawal records a fresh grant.

- review-pages: Raw review accepts a `take:ID`. Page numbers start at 1 and default to 1. Pages use the listening bridge's `digest`, `source_sample_rate`, `start_frame`, `end_frame`, and `duration_ms` fields, with `ref`, `stage: "raw"`, `scene`, `page`, a distinct `label`, and relevant `cue_ids`.

- review-pages: A page receipt provides `listen_args` to export compact mono via an `audio:` handle and a fresh `<path>`. It provides `next_args` while another page exists.

- review-pages: Take history exposes a chronological `observations` array. Each observation gives the take `ref`, `digest`, `stage`, `start_ms`, `end_ms`, `actor`, and verbatim `note`. Recording observations leaves the content revision intact.

- review-pages: Scene status exposes a `review` array for selected recordings. Each entry identifies `ref`, `digest`, and `stage`, with a coverage `status` of `unknown`, `partial`, or `complete`, plus `covered_frames` and `total_frames` in the source clock.

- review-pages: When directing the listener to unfinished review, `next` gives the first gap in `uncovered.start_frame` and `uncovered.end_frame`. Its `next_args` opens a review page containing the first uncovered frame, which may include preceding context.

- review-pages: The first page uses the existing `policy` and `authority` fields to describe current discretion. It provides the review instructions in `guidance`.

- review-pages: Pages cover up to 20 seconds with a 2-second overlap. Resume uses the first page containing the gap's opening frame.

- review-pages: Before the selected recordings have heard evidence, `next` leads to the recording check. A successful check hands off to review for that scene, and once evidence exists `next` resumes the first unfinished selection in scene and job order.

- review-pages: The CLI records the actor as `agent` for an explicit heard report. Timed cue IDs follow the page's source interval, untimed cues provide context for the performance, and an isolated recording identifies its own cue.

- batch-reels: Each plan entry has exactly one `file` or `ref` selector, with no repeated selector keys. Repeating the same selector and window is a duplicate, while distinct windows of the same source are valid.

- batch-reels: Batch results identify `sample_rate`, `channels` and the actual half-open `reel_start_frame` and `reel_end_frame` of the WAV. The `index` entries report `label`, `source_digest`, `source_sample_rate`, `source_start_frame`, `source_end_frame`, and absolute `reel_start_frame` and `reel_end_frame` for the portion included in that result.

- batch-reels: Inline batch and voice receipts use one-based `page` numbers and a default limit of 1 MiB for the whole encoded JSON response. Use `--page N` with the original batch or voice query to reopen a page directly.

- batch-reels: Voice comparison retains the ordered `clips` array with compact WAV playback. Performance clips include the selected take `ref`, `scene`, `cue`, and source and reel frame coordinates with the same names as the batch index, and `unresolved` entries identify the scene and cue.

- batch-reels: The active generation fallback uses the existing local reference excerpt format and reports the incoming source digest. A confirmed cue span must be tied to the selected take, so authored timing and general heard reports do not resolve a cue on their own.

- batch-reels: `compare --level-match` applies preview gain and reports `gain_db` and remaining sample-peak `headroom_db` for each clip. The matching target and algorithm are implementation choices.

- batch-reels: Batch inline pages use up to 20 seconds in compact mono or 3500 ms in stereo. Voice pages use up to 10 seconds on the compact reel clock. Without selectors, compare lists the voice's lines in active, ready scenes in scene and cue order.

- batch-reels: Level matching targets a compact excerpt sample peak of −6 dBFS and uses one gain across all pages of that excerpt. A silent preview reports zero gain and null headroom.

- transcript-evidence: Transcript import takes the bare take ID and returns a showable alignment in `ref`. Alignment reads return the take ref in `take`, the original audio digest in `audio_sha256`, the ordered input `segments` and any unmatched transcript passages in `unmatched_text`.

- transcript-evidence: Alignment and diff receipts expose ordered `matches` with `cue`, the bare `voice` ID, canonical `script_text` and `timing`. Estimated matches include `start_ms` and `end_ms` in the original take clock. Untimed matches omit those bounds or return null.

- transcript-evidence: Diff receipts use `take` and `audio_sha256` for source identity. Each entry in `differences` includes the `kind` (substitution, omission or addition), cue and voice, the respective words in `script_text` and `transcript_text`, and runnable `listen_args` for compact playback. With no transcript, `next_args` opens ordinary take review.

- transcript-evidence: Compare exposes timing on performance clips as `estimated`, `confirmed` or `explicit`. The `skipped` array identifies each skipped scene and its reason. Explicit cue selectors retain their existing scope and replace the automatic selection for the query.

- transcript-evidence: Transcript inputs bind to a performance take and the scene document current at import. Identical retries reuse the current alignment, and older references remain readable after scene edits or later imports. Import and review evidence use the current content revision.

- transcript-evidence: Segment ranges may meet at a boundary. Estimate cue timing by the positions of aligned words within each segment, and center omission playback on the surrounding transcript words.

- transcript-evidence: Rank estimated excerpts by mapped speech duration with a penalty for segments shared by different speakers and for authored overlap. Break score ties in cue order.

- reading-glossary: Inventory exposes `suggestions` with a `term` for each candidate in first-appearance order. Lookup returns `matches` in active scene and cue order, with `scene`, `cue`, bare `voice`, canonical `text`, and the preceding and following dialogue in the same scene as `before` and `after`.

- reading-glossary: A reading preview returns `changes` in scene and cue order, with `scene`, `cue`, bare `voice`, and the full spoken line `before` and `after`. The before and after lines use the current and proposed glossaries respectively, so removing a longer phrase can expose a shorter reading and setting an existing term can update its reading.

- reading-glossary: A reading accepts plain text. Acting tags adjacent to a matched phrase are preserved, while a tag inside the phrase blocks that substitution. A preview can show eligible `changes` alongside `blocked` entries that give `scene`, `cue`, `voice`, and `reason`. Applying a blocked preview fails and returns the blocked entries with the diagnostic.

- reading-glossary: Inventory uses capitalization, name particles, word length, and Unicode spelling as local heuristics over active dialogue, including drafts. Exact lookup matches case and uses Unicode letters, numbers, marks, connectors, and internal apostrophes to find whole phrases.

- reading-glossary: Substitution scans each line from left to right and uses the longest match at a given position. Inserted readings are used verbatim in a single pass. Setting an identical reading or removing an absent entry reuses the current revision.

- term-reels: Term comparison uses the glossary's case-sensitive whole-phrase lookup over active canonical dialogue, including drafts. The ordered `matches` array uses the glossary's scene, cue, voice, text, before, and after fields plus a one-based `occurrence` within each cue.

- term-reels: A match with a selected raw performance identifies it using `ref`, `source_digest`, and `stage`. Timing uses `estimated`, `explicit`, or `untimed`, with `start_ms` and `end_ms` for timed matches. A manual selector must identify a cue with exactly one occurrence and may be supplied once per cue.

- term-reels: Term comparison uses the batch reel response fields, 180 ms gaps, compact mono pages within the 1 MiB transport limit, and a complete stereo WAV for `--out`. Labels identify the scene, cue, and speaker.

- term-reels: `skipped` identifies each omitted scene, cue, and occurrence with a reason. Guidance explains how to inspect the audio and retry with `--at`. If every match is skipped, the result still includes the matches and guidance, and an export request creates no file.

- term-reels: Estimate each occurrence from the transcript words aligned to that phrase's position, including substitutions. An occurrence with no usable aligned frames remains untimed.

- term-reels: Compact term reel pages cover at most 10 seconds, using the same duration cap as voice comparisons.

- signal-analysis: The primary analysis is returned at the top level. `--compare` adds a second measurement with the same fields under `compare`, and a measurement of a retained take includes its `ref`.

- signal-analysis: Measurements use the listening bridge's `source_sample_rate`, `start_frame`, and `end_frame` and its half-open source frame boundaries. `channel_peaks` is in source channel order, while `downmixed_peak` and `rms` use the equal-weight mono mix of the original frames. Levels are linear relative to full scale, and silence allows zero or an explicit null.

- signal-analysis: `quiet_spans` and `tones` report half-open `start_ms` and `end_ms` in the source clock. Tones include `frequency_hz` and `concentration` on a scale of zero to one. `attack_candidates` gives `time_ms` and `rise_db`, with guidance to listen before identifying the sound.

- signal-analysis: Invalid time bounds return `INVALID_ANALYSIS_RANGE` with the affected file or take as `error.subject`. Validate the syntax and order of both ranges before opening either source.

- signal-analysis: Quiet and attack estimates use 10 ms RMS blocks from the louder channel, with quiet below −50 dBFS. An attack candidate rises by at least 12 dB over the preceding 30 ms, reaches at least −40 dBFS, and is grouped with candidates within 60 ms of its onset.

- signal-analysis: Tone estimates use the louder channel in each approximately 40 ms Hann-windowed spectrum. A tone needs at least 75 percent of the spectral energy near the dominant peak and consistent pitch over approximately 80 ms.

- listening-windows: The default receipt exposes a `plan` array in the existing batch entry format, ready to pass on stdin to `cue listen --batch -`. Receipts identify the target by its byte `digest` and include `ref` and the current project identity when the target is a retained take.

- listening-windows: A focus receipt reports `candidates` and their `count`. Each candidate has a distinct `label`, absolute half-open `start_ms` and `end_ms` in the target clock, and `listen_args` for a compact `cue listen` excerpt padded on both sides where the source permits.

- listening-windows: Sound candidates add a finite `score` and boolean `uncertain` in descending score order, with `guidance` to audition the candidates. A silent sample returns `SILENT_AUDIO` with the sample path in `error.subject`.

- listening-windows: Coverage uses windows of up to 20 seconds with 2 seconds of overlap. Focus playback requests 350 ms on each side of the candidate, clipped at the recording boundaries.

- listening-windows: Event candidates use audible runs with gaps of up to 30 ms bridged. Ending candidates bridge up to 150 ms between active blocks, show up to 450 ms of the end of each sustained run, and retain the final run even if it is brief.

- listening-windows: Sound search ranks absolute normalized waveform correlations in the target sample clock, using the stronger sample channel and the best correlation across target channels. It offers scores of at least 0.35, marks scores below 0.80 and constant templates uncertain, and suppresses lower-scoring peaks within half the sample length or 1 ms, whichever is longer.

- timing-check: The `sounds` array lists `sfx`, `ambience`, and `music` cues in document order. Each entry gives `cue`, `planned_start_ms`, and the nearest dialogue cue IDs in `before` and `after`, with null for absent values.

- timing-check: A pair receipt identifies the `scene` and selected raw performance by `ref`, `digest`, and `stage`. The `sound` and `line` objects give `cue`, `planned_start_ms`, raw `start_ms`, and `timing` (`estimated`, `explicit`, or `unavailable`), and `line.text` gives the canonical dialogue. Unavailable positions and differences are null.

- timing-check: Estimate the sound onset from an audio attack candidate near its authored start. Estimate the line from the current transcript alignment of the selected raw performance. Missing evidence leaves that position unavailable.

- timing-check: Return a `plan` array in the existing batch format, using the selected take ref and labels that identify the covered cues. Use focused excerpts for distant events and allow a shared excerpt when both events fall together.

- timing-check: Wrong or unknown cue kinds return `INVALID_TIMING_CUE`. Invalid manual offsets return `INVALID_TIMING_RANGE`. Both identify the offending cue in `error.subject`. Manual points use whole milliseconds and must identify a frame before EOF.

- timing-check: Select the nearest attack candidate within 1,000 ms of the planned sound start, preferring the earlier candidate on a tie.

- timing-check: Playback excerpts include up to 500 ms before and 2,500 ms after each available position, clipped to the recording. Return the excerpts in source order and merge windows that touch or overlap.

- timing-check: A pair with one available position offers playback for that position. If the selected recording fails validation, return the existing stale audio diagnostic with its take reference.

- review-ledger: Project and scene status expose an `approvals` array with `target`, `token`, `state`, and `blockers` for each target. Scene status includes the script, used voices, selected take targets including stale selections, and the scene itself. The revision-requested state is encoded as `revision_requested`.

- review-ledger: A scene needs current script, used voice, and required selected take approvals, with all required recordings usable. Listening reports can be recorded before or after approval.

- review-ledger: The CLI accepts `--actor agent` for the agent's own action and `--actor producer` to report the producer's choice. History records `attribution_source` as `agent` or `agent_reported` respectively. The CLI has no authenticated human identity input.

- review-ledger: `history [TARGET]` returns decision events in commit order in `decisions`, with the accepted token and the supplied rationale in `reason`. Decisions preserve the project content revision, and a stale token returns `STALE_DECISION_TOKEN` with the target in `error.subject`.

- review-ledger: Script and scene decisions expose the document version as `scene_revision`. Pass that value to `cue show scene:ID --at REV` to recover the document tied to the decision.

- review-ledger: Project status also lists alternate takes. Scene status lists selected takes, including a retained selection whose job was removed from the script.

- review-ledger: Scene approval checks the upstream verdicts when it commits. Upstream events leave the scene token valid while the scene's underlying inputs stay the same.

- review-ledger: Take approval covers the verified original and the script inputs for its recording job. A layered sound take follows its own cue when dialogue changes. A fresh decision can accept retained audio for the current inputs, and heard reports remain attached to their original audio.

- review-ledger: A voice decision covers its card, listening samples, and latest generation permission event. Changing listening samples can stale voice and scene approvals while preserving take approvals.

- review-ledger: Decision events report commit order in `position` and the supplied clock time in Unix milliseconds in `recorded_at`. `next` opens history for the earliest current revision request in active work.

- impact-preview: Commands and staged scripts return the same dependency object under `impact`. It lists `changed_fields`, `affected_scenes`, `recordings`, `stale_decisions`, `retained_approvals`, and `listening`. The field names for these edits are `text`, `direction`, `bible`, `strategy`, and `reading`.

- impact-preview: Recording dependencies identify the scene, job, and selected take when one exists. Report the local dependency as `changed`, `unchanged`, or `added` as applicable, with an independent `request_identity` of `unassessed` for imports without receipts.

- impact-preview: The decision lists use target references. Stale decisions include approvals and revision requests that lose coverage, and retained approvals are reported for targets in the affected scenes. Listening work identifies the scene and, when specific to a recording job, the job.

- impact-preview: A strategy change that drops a recording job reports its dependency as `changed` and preserves the selected take reference when one exists. Listening includes added or changed jobs still required by the proposal and uncovered audio on unchanged selected jobs in affected scenes. A bible change requests a scene-level review.

- impact-preview: A glossary change with no spoken substitutions reports `reading` as changed and lists no affected scenes. Repeating an existing reading or removing an absent entry yields empty impact.

- issue-intake: The input uses a bare issue `id` and an exact retained audio `ref`. A raw take belonging to the scene can be cited even when another take is selected.

- issue-intake: `remedies` is an array of distinct objects with `action` and nonblank `rationale`. Offer at least two of edit, regenerate, and accept, name one offered action in `recommendation`, and key `tradeoffs` by each offered action with text for `quality`, `continuity`, `performance_risk`, and `cost`.

- issue-intake: Filing and `issues ID` return the issue at the top level with its `scene`, opaque `issue_version`, and runnable compact `listen_args`. The issue version is independent of the project content revision, and `issues` lists records under `issues`.

- issue-intake: Project listening and review expose an `issue_report` with the scene and known audio identity, an `issue_args` command with a file placeholder, and `missing_inputs` named by JSON field. The listener supplies the expectation, observation, and evidence.

- issue-intake: For an open issue, `next` leads to the issue detail through `next_args` and names `cue decide issue:ID` as the remedy-recording command. It exposes the pending choices under `open_issues` and keeps the ordinary production stage and action under `planned_work`.

- issue-intake: A stale digest or damaged original uses the existing `STALE_AUDIO_SOURCE` diagnostic with the cited take as its subject.

- issue-intake: Refiling an identical report for the same scene returns its saved issue version. A different report requires a fresh ID.

- issue-intake: Resume leads with the earliest filed issue in an active scene. Reports for retired scenes remain available through `issues`.

- issue-intake: Batch listening identifies the scene and take when the whole plan points to one retained take. If the plan leaves the scene or take ambiguous, the reporting action asks the listener to supply the missing identity.

- editorial-authority: Omitting `--actor` records an agent choice. A producer choice passed via `--actor producer` follows the existing CLI convention for reporting the producer's decision.

- editorial-authority: The remedy flags are JSON booleans. Reports filed in the original format remain readable, and a local edit with neither flag set may still be chosen under delegated policy.

- editorial-authority: The decision receipt and issue detail return the active choice in `resolution` with `action`, `actor`, `reason`, `based_on`, `audio_sha256`, and `policy`. The `based_on` field records the supplied issue version, and the top-level `issue_version` identifies the resulting issue state independently of the project content revision.

- editorial-authority: An effective policy change after a selection exposes a fresh issue version and no active resolution. Issue detail retains superseded choices in chronological order in `prior_resolutions`, even when the policy returns to a previous mode.

- editorial-authority: Resume leads with the earliest open issue in an active scene, then the earliest selected remedy awaiting follow-up. If the cited original is missing or altered, resume asks for the exact bytes to be restored or for a fresh report and decision about different audio.

- verified-outcome: `verify` takes the bare issue ID and records the CLI actor as `agent`. Each recorded check advances `issue_version` independently of the project content revision.

- verified-outcome: `issues ID` exposes a passing check as `verification` with `ref`, `audio_sha256`, `stage`, `start_ms`, `end_ms`, `actor`, `outcome`, and `evidence`. The handoff in `next` exposes current passing checks in `issue_outcomes`, with each entry carrying the issue `id` and `verification` summary.

- verified-outcome: The report's optional `supersedes` field takes the bare ID of a resolved issue. Filing the successor removes the earlier outcome from the handoff and records a link from the earlier issue to its successor.

- verified-outcome: `history issue:ID` returns the issue reference and a chronological `history` array. Events use `action` values `file`, `decide`, `verify`, and `supersede` for filing, choosing, checking, and supersession, with `resolution`, `verification`, and `superseded_by` on the corresponding events.

- verified-outcome: Supersession advances the predecessor's issue version and permits one direct successor. A further correction can supersede the successor after it passes verification.

- named-performances: `takes SCENE` accepts a bare scene ID or `scene:ID` and exposes `earlier`, `matching`, `auditions`, and `sound_jobs` arrays with the raw selection's short ref in `current`. Associate an imported performance with the scene document in effect at its first import and use that document's revision to classify it against the current script.

- named-performances: Catalog rows expose `ref` as the scene-local short selector, `take` as the retained take reference, `digest`, `origin`, `source_path`, `available`, and `scene_revision` when known. The `names` array records each saved name and its reason, and `scene_revision` works with `cue show scene:ID --at REV` to recover the script.

- named-performances: `--compare NAME` replays the full saved performance. Timed selectors keep their labels in the shared batch reel response, with compact pages via `--page N` and complete stereo export via `--out FILE`.

- named-performances: `current` is reserved for the raw selection. A name and a short ref that identify different performances produce `AMBIGUOUS_PERFORMANCE_REF`, an unknown selector produces `PERFORMANCE_NOT_FOUND`, and both identify the selector in `error.subject`.

- named-performances: Short refs use `t1`, `t2`, and so on in scene-local recording import order, including sound jobs. Saved names are case-sensitive and scene-local. Colons delimit comparison times and a leading `--` starts an option.

- named-performances: A saved name is catalog metadata and preserves the project content revision. A retry reuses the binding when the retained take identity and exact reason match.

- switch-recording: `--select` accepts a retained `take:ID`. The take identifies its job, including an isolated sound job in a layered scene. A selection change advances the project content revision and its reason is readable in `cue history scene:ID`.

- switch-recording: Use `STALE_SCENE_BASE` for a stale selection base, `STALE_AUDIO_SOURCE` for an unavailable retained recording, and `PERFORMANCE_NOT_FOUND` for an unknown restore name. Identify the scene, take, or name respectively in `error.subject`.

- switch-recording: A named restore reactivates the original scene document revision under a new project content revision so evidence tied to that document can apply again. A switch that already matches the live document and take reuses the current project revision.

- switch-recording: A layered sound take can follow its unchanged source and cue across script revisions. Restoring a named performance requires each attached sound take to match a job in the destination scene and pass original audio verification.

- hosted-inspection: `project.title` reads the current title answer. Script object IDs are bare catalog IDs. An explicit scene lookup can read a retired scene, while `project.scenes` follows the active playback order.

- hosted-inspection: `scene.take(job)` returns the job's current raw selection or `None` for a recognized job with no selection. Reuse `SCENE_NOT_FOUND`, `VOICE_NOT_FOUND`, and `INVALID_RECORDING_JOB` for missing scenes, voices, and unknown jobs, with the failed selector in `error.subject`.

- hosted-inspection: `scene.stale` includes a scene whose earlier approval has lost coverage after a script change. A scene with current approved inputs reports false.

- hosted-inspection: A plain `run` receipt includes project identity, content revision, `mode: "preview"`, and a `reports` array. Field projection uses the requested `fields` and parallel column positions in each row of `rows`.

- hosted-inspection: A hosted lookup failure in a script adds `error.line` and `error.operation` to its diagnostic. The line is one-based and identifies the failed call, including within a function.

- hosted-inspection: `cue api` returns callable or browsable topic names in `families`. A family or symbol lookup returns `symbols` entries with `name`, `signature`, `returns`, `modes`, `units` where applicable, and `examples` with runnable `args` and optional `stdin`.

- hosted-inspection: Object member topics use their family name, as in `project.scene` and `Scene.take`. Unknown topics return `API_SYMBOL_NOT_FOUND` with the topic as the subject and a valid nearby name in the hint.

- hosted-inspection: Hosted objects serialize as their bare ID, type, and content revision. Cue summaries also include the owning scene ID, and unset cue times return `None`.

- hosted-inspection: Each report captures its value at the call. Generic Starlark failures use `SCRIPT_FAILED`, and parse and name resolution errors identify their phase as the operation.

- host-boundaries: `cue api limits` reports effective integer ceilings in `limits` as `program_bytes`, `argument_bytes`, `steps`, `result_bytes`, and `time_ms`. The host can lower individual ceilings with a JSON object in `CUE_HOST_LIMITS` via the supplied environment lookup. Program bytes count the explicit source, argument bytes count separate hosted command operands such as a script path, and result bytes cover the whole successful JSON receipt.

- host-boundaries: A paged collection uses `items` for ordinary summaries or `fields` and `rows` for an explicit projection. Each page has `total` and the remaining `omitted` count. A continuation carries `next` and `expires_at` in Unix milliseconds. `show PAGE` returns the page fields with the originating project and revision. At expiry, return `REPORT_PAGE_EXPIRED` with guidance to rerun the original query.

- host-boundaries: Argument bytes default to 64 KiB, and each run, eval, or page receipt defaults to 1 MiB. Positive integer overrides can lower those ceilings, and hosted captures are limited to 16 MiB with 128 levels of nesting.

- host-boundaries: Report pages expire after one hour in the user cache and are scoped to the resolved project root and marker identity. If an individual remaining row cannot fit in a page, return `LIMIT_EXCEEDED` instead of issuing an unusable continuation.

- private-working-state: `Scene.line(id)` takes a bare dialogue cue ID and exposes `text` and `set_text(text)`. `Voice.direction` is readable and assignable on the working copy. `project.brief.update(title=...)` stages the working title and `project.brief.update(bible=...)` stages long-form Markdown using the document exchange rules. Policy changes require the existing producer choice command.

- private-working-state: Direct apply returns `mode: "apply"` and a `receipt` with `id`, `actor`, `reason`, `prior_revision`, `revision`, and `recorded_at` in integer Unix milliseconds. The CLI actor is `agent`. The host samples the receipt clock after staging and before acquiring the catalog write transaction. A successful run with no content changes returns a receipt with equal prior and resulting revisions.

- private-working-state: A changed base returns `STALE_RUN_BASE`. A current policy that requires the producer to choose the edit returns `RUN_AUTHORITY_REQUIRED`. When both checks fail, either diagnostic can identify the conflict.

- private-working-state: A changed script or reason under a successful key returns `RUN_KEY_CONFLICT`. The reason is an apply argument for retry identity. Failed runs leave the key available.

- private-working-state: Working and base brief handles expose `title` and `bible` for inspection. A title-only edit reports `title` in `changed_fields` as a project metadata change.

- private-working-state: Direct apply permits the supported edits under delegated and autonomous policy. Consultative policy permits receipts for runs with no net content changes.

- script-authoring: `project.add_scene(id, title=..., source=...)` also fills the existing empty opening draft in place and can set its source explicitly. `scene.set_location(name, exterior=...)` exposes the name through the existing `location` string and preserves the supplied boolean in `exterior` on scene reads.

- script-authoring: `project.add_voice` accepts optional `character` notes. `scene.say(voice, text, id=..., direction=...)` saves direction as the dialogue turn's delivery, and `scene.effect` accepts `duration_ms` and keeps the authored effect name in the cue's `sound` field.

- script-authoring: `scene.script.summary()` exposes ordered `cues` with `id` and `kind`, `roles` as bare voice IDs in first-speaking order, and the staged draft's `blockers`. Preview impact identifies new scene and voice references under `added_scenes` and `added_voices`.

- script-authoring: A scripted strategy change revalidates existing active scripts against the proposed strategy and leaves the frozen brief version intact. A sound cue named `performance` conflicts with the dialogue job in a layered strategy, so the change returns `INVALID_RECORDING_JOB` identifying the cue and preserves the prior strategy and script.

- script-authoring: An effect with no duration uses 1,000 ms. `scene.set_location` defaults `exterior` to false, and dialogue drafted without direction still has a delivery blocker.

- script-authoring: A run that returns a scene to its starting membership cancels that staged transition. A committed membership change records the reason for the transition that remains.

- immutable-clips: `report(audio_value)` exposes `digest`, `stage`, `source_sample_rate`, `source_channels`, and `source_frames` alongside the working `sample_rate`, `channels`, and `frames`. For a source selection, `time_map.start_frame` and `time_map.end_frame` locate the clip in the take's source-aligned 48 kHz clock.

- immutable-clips: A clip's arguments are relative to its immediate input. A source extent that falls between working frames rounds up, consistent with existing stereo playback.

- immutable-clips: A hosted run exposes requested auditions under `audio` in call order. Each entry uses the bridge's `handle`, `label`, `digest`, `stage`, `duration_ms`, and `expires_at` fields, with `start_frame` and `end_frame` in the source-aligned working clock for excerpts of a take. Unprocessed take excerpts keep the `raw` stage.

- immutable-clips: Hosted audition handles replay through `cue listen HANDLE --out FILE` as 48 kHz stereo WAVs. Use `INVALID_AUDIO_HANDLE` for retrieval in a different project and `AUDIO_HANDLE_EXPIRED` once the expiry timestamp is reached, with the handle as the diagnostic subject and guidance to reopen the correct project or rerun the script.

- immutable-clips: Synthetic silence uses the digest of its full 48 kHz stereo WAV and measures excerpt ranges from the start of that generated audio. Nonzero gain and fades use the `preview` stage and retain the input digest and time map. Fades are linear and gain saturates at the PCM16 limits.

- immutable-clips: Auditions use the existing one-hour cache lifetime and scope retrieval to the physical project root and marker identity. Hosted audio uses cumulative decoded frame, scratch byte, and audition frame limits that can be lowered through `CUE_HOST_LIMITS`.

- cut-and-insert: The frame variants are `audio.join_frames`, `Audio.insert_frames`, `Audio.replace_frames`, and `Audio.remove_frames`. `crossfade_ms` on `audio.join` and `crossfade_frames` on `audio.join_frames` accept either one duration for every join or a list with one duration per join in playback order. An omitted join overlap is zero, and an explicit gap is an `audio.silence` part.

- cut-and-insert: A composed audio report exposes `time_map.spans`. Each span gives half-open `result_start_frame` and `result_end_frame` on the result's 48 kHz clock and a `kind` of `source` or `gap`. Source spans also give `source_digest`, `source_start_frame`, and `source_end_frame` on their source-aligned working clock. Overlap contributors share the corresponding result frames.

- cut-and-insert: Audio reports expose each abrupt-cut advisory in `warnings` with `cut_frame` and `suggested_frame` relative to the immediate audio being cut. Suggestions leave the requested cut in place.

- cut-and-insert: Splices are available in `cue run`. An insertion at either endpoint uses a single overlap, and removing the full range returns a reportable zero-frame value.

- cut-and-insert: A one-frame overlap samples the midpoint of the equal-power curve. Abrupt cuts search within 10 ms for a lower local peak across both channels and report the original cut frame when no quieter boundary is found.

- integrated-master: `gap_before_ms` inserts silence before the named cut, `crossfade_ms` overlaps the preceding audio with the start of the named cut, and `tail_ms` appends silence after the last cut. A cut ending at EOF includes the fractional final millisecond.

- integrated-master: `mix-check` reports `take`, `source_digest`, `source_sample_rate`, `source_frames`, and `source_duration_ms` for the decoded selection. Its 48 kHz stereo result reports `sample_rate`, `channels`, `frames`, `peak`, `overloads`, and `time_map.spans`, using the existing frame map with names on the source spans and source-clock `warnings.cut_frame` values for loud cut boundaries. Peak and overload measurements use the signal before PCM16 encoding.

- integrated-master: `audition` selects a join by the incoming cut name and defaults to the first join. The result identifies `join`, gives the absolute `output_start_frame` and `output_end_frame` on the 48 kHz output clock, and provides the intersecting `time_map.spans` in those same absolute coordinates. Stereo playback is at most 3,500 ms and uses an `audio_url` or a handle for the exact window.

- integrated-master: `render` and `master` return an exportable `ref`, the WAV byte `digest`, and a `manifest` with the mix report fields. A supplied draft gives a `preview` and `master` gives a `master` in `stage`. Use `cue export REF PATH` to copy either artifact to a fresh path.

- integrated-master: A draft digest mismatch or changed original uses `STALE_AUDIO_SOURCE` with the selected take as its subject. Invalid cut fields use `INVALID_MIX_DRAFT` with the cut name when known, an unknown join uses `INVALID_MIX_JOIN` with the join name, and an overload that prevents finalization uses `MIX_OVERLOAD` with corrective guidance.

- integrated-master: Cut names must be unique. A join can insert a gap or use a crossfade, and a crossfade cannot reuse frames already overlapped by the preceding join.

- integrated-master: `overloads` counts individual channel samples above full scale in absolute amplitude. Preview audio with overloads encodes those samples at the PCM16 limits.

- integrated-master: A render without a draft has stage `render`. All saved mixes use project-scoped `render:` references derived from the stage, manifest, and WAV digest.

- line-assembly: `gap_ms` and `crossfade_ms` apply before the line that contains them. Crossfades use the existing equal-power default.

- line-assembly: The check receipt reports `draft`, `sample_rate`, `duration_ms` rounded up, and linear `peak` before PCM encoding. Its ordered `lines` entries give the original file-byte `source_digest`, `source_sample_rate`, and half-open `source_start_frame` and `source_end_frame` in the decoded clock, plus `output_start_frame` and `output_end_frame` on the 24 kHz output clock shared with render.

- line-assembly: A prepared plan uses narrator speakers, distinct relative suggestions for take paths, and zero trims, gaps, overlaps, and gains. The plan requires an explicit boolean `draft`, and checking a draft with all takes available returns measurements and `draft: true`.

- line-assembly: Missing files, zero-byte files, and blank take paths produce `LINE_TAKES_MISSING`. Check returns the draft status and an ordered `missing` array with each one-based `line` number and its authored `take` value.

- line-assembly: Invalid plan fields or joins use `INVALID_LINE_PLAN`. Rendering an otherwise ready draft returns `LINE_PLAN_DRAFT`, and render reuses `MIX_OVERLOAD` for clipping and `AUDIO_OUTPUT_EXISTS` for an occupied destination.

- line-assembly: Omitted trim, gap, crossfade, and gain fields default to zero. Trims round up to whole source frames, and stereo takes are averaged before gain and crossfading.

- line-assembly: A gap on the first line inserts leading silence. Each crossfade uses the available frames of its two adjacent lines, excluding frames already used in an earlier crossfade.

- line-assembly: Prepared paragraphs join wrapped lines with a space and suggest `takes/line-001.wav` and subsequent numbered paths. A take that decodes to zero frames is empty.

- stage-performance: A raw issue can be ambiguous when the active edit contains multiple occurrences of its cited interval. If a proposed repair changes only one occurrence, ask which occurrence the issue refers to before applying the repair.

- stage-performance: Committed performance edits use the `edited` review stage. A staged edit with clipping can be auditioned privately, and apply rejects it before replacing the active edit.

- frozen-alternatives: A saved run returns ordered `candidates`, and `cue proposals` returns the saved summaries under `proposals`. Each summary exposes `id`, `label`, `base` as the captured content revision, `preview_digest` as the frozen mix digest, ordered `previews` as evidence IDs, `expires_at` in Unix milliseconds, and `applicability` as `applicable`, `stale`, or `expired`.

- frozen-alternatives: `cue show ID` expands the summary with sibling IDs in `siblings`, frozen `operations` and `impact`, the original take identity and clock in `source`, and format settings in `renderer`. It reports the captured `policy` and option-specific `repairs` using the issue ID, version, original audio ref, digest, range and recorded resolution.

- frozen-alternatives: Private candidate listens use the run's ordinary labeled `audio` handles. Saved details expose ordered `windows` with the preview IDs, digest, labels and half-open bounds in the renderer's frame clock, and `cue listen ID` starts at the first saved window and continues through each in call order.

- frozen-alternatives: A saved option expires after one hour. Expired and stale options remain inspectable and playable from their retained audio. A changed content base or linked issue version, unavailable source or prior edit, or new unresolved issue on the captured audio inputs marks the option stale before expiry.

- frozen-alternatives: Repeated nominations of the same candidate retain its first position. Proposal playback numbers stereo parts across the saved windows, starts a new part at each window boundary, and accepts `--out` to save the selected part.

- apply-frozen-choice: Apply returns a `receipt` with the existing run receipt fields and a `proposal` field for the selected comparison member. `cue history PROPOSAL_ID` returns the same receipt under `receipt` alongside the current project identity and revision.

- apply-frozen-choice: The CLI records the apply actor as `agent`. A producer's required remedy choice follows the existing `cue decide issue:ID --actor producer` convention.

- apply-frozen-choice: The first successful apply fixes the recorded reason. Later invocations with that proposal ID and a valid reason return the historical receipt alongside the live project identity and revision.

- apply-frozen-choice: `next` exposes applicable options in `pending_choices` and identifies the committed result and its half-open 48 kHz frame interval in `verification_window` when rechecking leads the handoff.

- apply-frozen-choice: Proposals saved before this change remain available for inspection and playback and require a fresh preview before selection.

- edit-recall: An edited name shares the existing scene-local name namespace and uses the existing whole-name and timed comparison selectors. Saved edit playback with damaged render bytes or a changed source returns `STALE_AUDIO_SOURCE`.

- edit-recall: `cue show edit:ID` exposes `ref`, `scene`, `digest`, `frames`, and `time_map.spans` on the 48 kHz edit clock. `cue takes SCENE` exposes chronological `edits` entries with `ref`, `reason`, `parent`, and `current`, where the parent is the edit active immediately before the commit.

- edit-recall: `scene.edit_at(ID).audio` exposes the full saved audio for a bare committed edit ID or saved proposal ID belonging to the scene. Pass the audio to `scene.set_edit` to stage it against the live edit.

- edit-recall: Edit history entries expose any saved comparison names and their reasons under `names`.

- repair-coverage: An edited review page returns `time_map.spans` clipped to the page. Result frames stay absolute on the 48 kHz edit clock, source contributors use the existing source-aligned frame map, and generated silence uses `kind: "gap"`.

- repair-coverage: A later edit that moves or changes a previously verified passage makes the check outstanding again. Its earlier pass remains in issue history with the original edit identity.

- host-editorial: Hosted status, history and issue queries accept optional `scene=` and `target=` filters and expose the command fields as Starlark dictionaries. A scene status follows `cue status SCENE`, and filtering it by target narrows its approvals. An issue query retains the ordered `issues` list even when it selects one target.

- host-editorial: `project.proposals(scene=...)` returns ordered summaries, and `project.proposals(target=ID)` returns the selected comparison detail. `project.impact().summary()` keeps the existing impact shape.

- host-editorial: Review measurements accept an `Audio` value, and `review.analyze(audio, start_ms, end_ms)` measures a half-open window on that value's clock. `review.term_matches(term, scene=..., audio=...)` uses the selected raw performance when audio is omitted and maps available timing onto the supplied audio when present.

- host-editorial: `project.issue(scene, report)` accepts the command report as a dictionary and returns an issue handle with the current `issue_version`. `issue.resolve(action, version=..., reason=...)` and `issue.verify(outcome, ref, start_ms, end_ms, version=..., evidence=...)` use explicit versions and the caller's agent identity. An identical report reopens the handle at the latest staged or saved version.

- host-editorial: When supplied audio splits, truncates, or repeats a term's source interval, the match retains its canonical occurrence and lists the surviving contributions in `result_windows` on the supplied audio's 48 kHz clock. A single complete contribution also supplies the estimated millisecond bounds.

- host-editorial: A run that stages issue changes cannot save a comparison with `--propose`. Saving a comparison requires committed issue reports and remedy choices.

- sound-library: Sound import and inspection expose `ref` as `sound:ID`, the WAV `digest`, and `sample_rate`, `channels`, and `frames` on the stereo working clock. `cue sounds` returns summaries under `sounds` in creation order.

- sound-library: For a file or retained recording, `source_digest` identifies the original bytes. `source_sample_rate`, `source_start_frame`, and `source_end_frame` describe the half-open selection on its decoded clock, with the rounded-up EOF time resolving to the last frame boundary.

- sound-library: Reuse `SILENT_AUDIO` for a silent selection and `STALE_AUDIO_SOURCE` for damaged retained source or sound bytes. A retained-media diagnostic names the affected reference.

- sound-library: A hosted extraction records the input Audio value's source digest and selection bounds on its source-aligned 48 kHz working clock. The saved sound's Audio starts at frame zero and uses the saved WAV digest.

- sound-library: Saving a sound advances the project content revision. Hosted preview lists staged references under `impact.added_sounds`. Hosted apply follows run authority and commits library additions with its receipt. Proposal mode requires sound additions to be committed in a separate run.

- room-treatment: The file settings object and the keyword settings to `audio.treat(source, **settings)` share `fade_in_ms`, `fade_out_ms`, `gain_db`, `pan`, and `acoustics`. The `acoustics` object contains `highpass_hz`, `lowpass_hz`, `width`, `end_pan`, and `reflections`, whose entries use `delay_ms`, `gain_db`, `pan`, and optional `lowpass_hz`.

- room-treatment: Omitted filters bypass processing. An explicit cutoff must be strictly between zero and Nyquist, and a two-cutoff band must have a strictly lower high-pass cutoff. Pan uses linear stereo balance with unity gain on the favored channel.

- room-treatment: Cutoffs use first-order filters on the 48 kHz working clock. Reflections are delayed copies of the filtered source extent, so the output ends after the source's final frame plus the longest configured delay.

- room-treatment: Room treatment rounds and saturates the summed result once for PCM16. The standalone receipt reports clipping, and a one-frame direct signal uses the starting pan.

- scene-placements: Placement settings reuse the room-treatment keywords. `trim_start_ms` and `trim_end_ms` count inward from the dry asset's ends before treatment. `placement.replace(audio)` keeps the ID and occurrence settings, and `placement.remove()` removes that occurrence.

- scene-placements: Hosted placement reports and the `placements` array in `cue show scene:ID` expose the same metadata in placement order, including `anchor`, `gain_db`, and `pan`. `sound_id` and `dry_digest` identify the asset, `source_start_frame` and `source_end_frame` describe its trimmed span, and `start_frame`, `direct_end_frame`, and `end_frame` describe the half-open placement and tail on the 48 kHz scene timeline.

- scene-placements: Scene status exposes the current placement mix in `review` with stage `mix`. Its stable reference works with `cue review` and `cue listen`, and superseded mix references remain playable after audition handles expire.

- scene-placements: Duplicate placement IDs and invalid placement settings use `INVALID_PLACEMENT` with the bare placement ID as subject, and final mix overload uses `MIX_OVERLOAD` with the scene reference as subject. Placement repairs use the existing issue diagnostics and `project.link_repair(id, version)`.

- scene-placements: Placements take the whole dry `project.sound(id).audio` value. Each occurrence applies its own trims to that value. Explicit mix rendering and apply both check overload after summing the performance and all placements.

- scene-placements: A net change to the occurrence settings creates a new mix review reference even if cancellation produces identical WAV bytes. The scene approval includes the committed mix identity. Removing the final occurrence leaves a performance-only mix when the scene has a performance.

- verified-anchors: In `cue mark`, a dialogue cue ID takes a nonempty half-open span. Equal start and end with a distinct marker name records a point on that take for `take.marker(name)`. A digest mismatch returns `STALE_AUDIO_SOURCE` for the take.

- verified-anchors: Apply `offset_ms` after mapping the verified source position onto the output clock. Use the existing `start_frame`, `direct_end_frame`, and `end_frame` fields for resolved placement positions on the 48 kHz scene clock.

- verified-anchors: `project.impact().summary()` exposes unresolved entries in `unresolved_placements`, with `scene` as the scene ref, `placement` as the bare ID, and a `reason`. A conflicting placement call uses `INVALID_PLACEMENT`. Rendering with an unresolved anchor uses `UNRESOLVED_PLACEMENT_ANCHOR` with an affected placement ID as the subject.

- verified-anchors: A point follows the first original frame at or after its time and must identify a frame before EOF. A line span can end at rounded-up EOF and includes the exact final frame.

- verified-anchors: Placing a sound captures the current confirmed range and exact take identity. Updating a mark supplies new evidence for subsequent placements. Remove and recreate an existing placement to bind it to a different confirmation.

- verified-anchors: Source offsets can be signed whole milliseconds as long as the resolved occurrence fits within the scene timeline. A changed mark advances the content revision and repeating the same mark reuses it.

- gain-automation: `master_sha256` identifies the 48 kHz stereo dry master WAV bytes after performance edits and before envelopes and placements. A recheck can bind updated intervals to the digest of the auditioned dry edit.

- gain-automation: Envelope fades reach both endpoints within their fade frames, following the existing linear fade convention. The two fades together must fit inside the interval.

- gain-automation: `replace_ms` counts from the placement's resolved start. It must fit within both the trimmed direct sound and the remaining dry scene, and `mix-check` warns that the original dialogue under the patch can be affected.

- gain-automation: `scene.set_envelopes` replaces the scene's entire interval list. Use `mute: True` for a mute target and an empty list with the current dry digest to clear the envelopes.

- gain-automation: A positive `replace_ms` binds the suppression span to the current dry master digest. After a dry change, reaudition the span and recreate the replacement placement. An omitted or zero duration leaves the placement additive.

- gain-automation: The scene form of `mix-check` returns `master_sha256` for the dry edit and measures the mix when automation is active. `master` continues to export the dry edit.

- layered-dialogue: A layered draft uses `version: 1`, optional `lead_in_ms`, an ordered `gaps` array, and a `layers` object keyed by bare sound cue ID. Each gap uses `name` and original-clock `at_ms`, with optional `duration_ms` for a fixed pause and `fade_ms` for linear fades at the two dialogue boundaries.

- layered-dialogue: Each layer's `audio_sha256` binds the selected recording for its cue. A standalone layer selects exactly one of `anchor: "start"` for chapter frame zero, `anchor: "finish"` for dry dialogue end, `gap: NAME` for the named gap's start, or `after: CUE` for the confirmed line's rebased end. The resolved start must lie from chapter zero through dry dialogue end, inclusive, and the layer may extend beyond that boundary.

- layered-dialogue: An insert gap lists its layer IDs in `effects`. An inserted layer's `offset_ms` is relative to the gap start or the preceding layer's direct end, and `hold_ms` follows the last direct end. Only cues named by the draft participate in the mix.

- layered-dialogue: `normalize_peak` is a linear full-scale target for the trimmed direct signal before the existing fade, gain, pan, and room treatment settings. `trim_start_ms` and `trim_end_ms` reuse the existing placement trim convention.

- layered-dialogue: The mix-check report and render manifest use `clock: "chapter"`, the existing `time_map.spans` convention, ordered `gaps` with `name`, `source_frame`, `start_frame`, and `end_frame`, and `speech_spans` with `cue`, `start_frame`, and `end_frame` from confirmed performance marks. Resolved `layers` are keyed by cue and report `source_digest`, the trimmed working-frame bounds `source_start_frame` and `source_end_frame`, and chapter-local `start_frame`, `direct_end_frame`, and `end_frame`.

- layered-dialogue: Invalid draft settings use `INVALID_MIX_DRAFT` with the affected gap or cue as subject when available. Reuse `RECORDING_CHECK_FAILED` for an absent selected recording and `STALE_AUDIO_SOURCE` for an altered recording or digest mismatch, naming the cue for a layer and the take for the dialogue.

- layered-dialogue: Gap cuts are strictly increasing on the selected performance's working clock. An insert or an unfaded interior fixed gap uses the existing stereo cut threshold, and a cut through a confirmed speech span is invalid even with a fade.

- layered-dialogue: A gap on a confirmed line's start shifts that line, and a gap on its end follows the line. Tail silence follows the later of dry dialogue end and the final treated layer frame.

- layered-dialogue: An omitted gap or layer collection is empty. Normalize a nonsilent trimmed signal to a target above zero and at most one.

- beds-and-ducking: A layer's `until` object uses the existing anchor selectors `anchor`, `gap`, or `after` to give an exclusive chapter end frame. Omitted or zero `crossfade_ms` joins repetitions without overlap.

- beds-and-ducking: Detect activity in the compiled dry dialogue on chapter-aligned windows. Report merged intervals as `active_speech_spans` with half-open `start_frame` and `end_frame`, alongside the confirmed cue times in `speech_spans`.

- beds-and-ducking: Use the full 120 ms anticipation when the chapter contains that much audio before the detected onset. An omitted or zero `duck_db` preserves the layer's configured level.

- beds-and-ducking: A positive `crossfade_ms` requires a standalone `until` loop. Normalize from the trimmed source and apply treatment across the looped direct span, with reflections retaining their ordinary decay after the endpoint.

- beds-and-ducking: A window is active at −50 dBFS RMS or above in either dry dialogue channel after boundary fades. Ducking ramps linearly in amplitude over the treated layer, using the stronger attenuation when ramps meet, and positive `duck_db` is invalid.

- aligned-stems: With `--stems`, the render receipt exposes `stems` keyed by `dialogue`, `effects`, `ambience`, `music`, `unscored`, and `master`. Each entry has the standard exportable `ref` and WAV `digest`, and the top-level render reference and digest identify the same master.

- aligned-stems: The shared manifest retains the layered mix clock, source hashes and ranges, adds `gain_db` to each resolved layer, and reports each artifact's linear peak in `peaks` using the encoded PCM samples. All six artifacts cover the whole chapter clock, with silent stems for empty groups.

- aligned-stems: Stem, unscored, and master sums must fit the signed PCM16 sample range. Report a failure as `MIX_OVERLOAD` with the scene as the subject.

- aligned-stems: `scene.mix.set_layers(edit)` takes a dictionary with the same fields as a layered JSON draft. Layer edits are reported as `layers` in `impact.changed_fields` and use the existing scene-level listening entry, mix review stage, and repair-link diagnostics.

- aligned-stems: Stem exports and committed layered mixes use the same grouped PCM encoding. Standalone layered draft previews without `--stems` retain the existing full-precision summation.

- aligned-stems: A committed layered draft retains its resolved chapter clock and WAV in scene mix history. Clear existing placements and envelopes before staging a layered draft, then use the layered draft to change that mix.

- gap-suggestions: `suggest` returns an editable version 1 layered JSON object in `draft` that can be saved for `mix-check`, `render`, `audition`, or reuse as `TEMPLATE`. In script order, `suggestions` identifies each effect by `cue`, its preceding dialogue by `after`, and timing as `estimated`, `uncertain`, or `explicit` for a template override. Report unassigned quiet intervals in `candidate_silences` with `start_ms` and `end_ms` on the selected recording's clock.

- gap-suggestions: A supplied template retains its explicit gap and layer settings, with digest discrepancies using the existing `STALE_AUDIO_SOURCE` checks. Begin the room layer at chapter zero and give selected music an explicit standalone anchor.

- gap-suggestions: Layered `audition` returns `windows` for the chosen sound cue or the draft's sound cues in chapter order. Each entry identifies `cue` and uses the existing `output_start_frame`, `output_end_frame`, and stereo playback fields. Refinements return a separate `draft` object. `--at-ms` and `--hold-ms` set the insert gap's original-clock cut and final hold, while `--offset-ms` and `--gain-db` set the selected layer's values.

- gap-suggestions: Generated cuts require one locally quiet interval between the neighboring line estimates, within 750 ms of the preceding line end. Effects without a unique cut stay unplaced, and their suggestions include the selected sound digest when one is available.

- gap-suggestions: New music defaults to the end of the dry dialogue timeline. Explicitly timed script pauses are included where their quiet cuts fit the supplied template.

- program-timeline: `cue program [--check] [PLAN]` and `cue render program [PLAN]` accept optional caller-relative or absolute JSON with `gap_ms` and `gap_before_ms`, a map from bare scene IDs to whole milliseconds. The same fields are keyword arguments to `project.program.render()`, which returns an Audio value for hosted inspection and audition.

- program-timeline: An omitted gap is zero before the first chapter and uses `gap_ms` between chapters. An explicit override, including zero, takes precedence for its chapter.

- program-timeline: Check returns the manifest at the top level. It includes the complete WAV byte `digest`, `input_revision`, format, extent, peak, and ordered `chapters` with `scene`, `scene_revision`, `dry_digest`, `rendered_digest`, `start_frame`, `end_frame` and `peak`. The dry digest covers the edited dialogue timeline before added sound and mix processing, and peaks use linear full scale from encoded PCM.

- program-timeline: Render returns the exportable master `ref` and `digest`, the check data under `manifest`, and exportable `chapter_artifacts` keyed by bare scene ID. `cue show program` recalls the latest successful CLI program render and its saved input revision.

- program-timeline: Use `SCENE_NOT_FOUND` with the supplied scene ID for an unknown override, `PROGRAM_EMPTY` with subject `program` for an empty roster, and `PROGRAM_TOO_LARGE` with subject `program` for a RIFF size overflow. Reuse the existing source verification diagnostics for stale scene inputs.

- program-timeline: An override for a known retired scene has no effect while that scene is retired. Invalid gap values and malformed plans use `INVALID_PROGRAM_PLAN`. Showing a program before its first saved render uses `RENDER_NOT_FOUND`.

- assembly-direction: `Program.edit()` returns an independently mutable dictionary with `order`, `gap_ms`, `gap_before_ms`, `dry_pins`, `transitions`, and `placements`. With no saved edit, start from the active roster with zero default gap and empty overrides. `set_edit(edit)` snapshots the value, and hosted render and CLI program commands without an explicit plan use the staged or committed edit.

- assembly-direction: A transition gives bare scene IDs in `from` and `to` and a positive `overlap_ms` on their shared boundary. It takes the place of the default gap, conflicts with a positive explicit gap before the incoming chapter, and uses the existing equal-power stereo overlap.

- assembly-direction: A placement gives `id`, `sound_id`, and either `at_ms` on the program clock or `chapter` with `offset_ms` measured from the resolved chapter start. It reuses scene placement treatment settings. In the manifest, transitions use scene references and half-open `start_frame` and `end_frame`. Program placements use `start_frame`, `direct_end_frame`, and `end_frame` on the 48 kHz program clock. Chapter `rendered_digest` still identifies the scene mix, while exported chapter WAVs contain the corresponding program-master frames.

- assembly-direction: `dry_pins` maps bare scene IDs to the current chapter `dry_digest`. Pin a per-chapter gap's incoming scene, both transition endpoints, and the chapter of a relative placement. Invalid roster entries, missing or stale pins, and invalid joins use `INVALID_PROGRAM_PLAN` with the affected chapter as subject.

- assembly-direction: Retirement leaves saved timed overrides visible for explicit removal or remapping. `project.impact().summary()` reports them in `unresolved_program_overrides` with the retired `scene` and `reason` plus either the `placement` ID or transition `from` and `to` scene references. Rendering with orphaned overrides returns `UNRESOLVED_PROGRAM_OVERRIDE` with corrective guidance.

- assembly-direction: `cue show program` adds a `stale` flag to the saved render based on its assembly inputs. A render stays exportable after its inputs change. Direct assembly changes use the existing `project.link_repair(id, version)` diagnostics and validate moved issue intervals against the old and new chapter clocks.

- assembly-direction: The active order preserves the saved relative order of surviving chapters. A restored chapter resumes its saved position when the edit still includes that position, and newly active chapters without a saved position follow in source order.

- recurring-reel: Sample reels accept `--before-ms N` and `--after-ms N` for half-open context windows around an occurrence, including a known reflection tail before adding the trailing context. Hosted calls use `before_ms=` and `after_ms=`.

- recurring-reel: Receipts provide an `occurrences` array in excerpt order with `method` set to `manifest` or `similarity`, program-clock `start_frame`, `direct_end_frame`, and `end_frame`, and `scene` and `scene_start_frame` when mapped to a chapter. Known occurrences include `placement`, `dry_digest`, and room settings in `treatment`, and waveform occurrences include `uncertain`.

- recurring-reel: `review.reel` accepts a list of audio values or `(label, audio)` pairs, with optional `match_level=`, or a rendered program Audio and a dry sample Audio for occurrence search. Both `review.reel` and `review.compare` return listenable Audio whose report includes the shared reel `index` and any occurrence or diagnostic metadata.

- recurring-reel: `review.compare(before, after, around=ID)` resolves the same bare ID independently on each render, and explicit `before_range=[start_ms, end_ms]` and `after_range=[start_ms, end_ms]` select manual ranges. An unresolved placement uses `REEL_RANGES_REQUIRED` with the placement ID as its subject.

- recurring-reel: `reel --out DIR` returns the exported WAV in `path` and uses `AUDIO_OUTPUT_EXISTS` for an occupied destination. An inconsistent supplied manifest uses `INVALID_REEL_MANIFEST` with the manifest path as its subject.

- recurring-reel: When the full dry sample cannot fit anywhere in the program, the similarity scan is unavailable even if a trimmed placement is known. Put `SIMILARITY_UNAVAILABLE` and an actionable hint in `diagnostics` alongside the exact excerpts.

- recurring-reel: Context defaults to zero on both sides and clips at the source boundaries. The incoming chapter supplies the scene clock for waveform matches that begin in a transition.

- recurring-reel: Level matching uses the louder stereo sample peak per excerpt and targets −6 dBFS. Reports give the applied gain and measured headroom. Inline command playback uses the existing 1 MiB reel limit, with a fresh directory export for larger reels.

- program-proposals: A program candidate uses `candidate.listen(start, end)` with half-open milliseconds on the frozen program clock. Proposal details expose the frozen assembly edit in `operations.program` and identify the 48 kHz window coordinates with `clock: "program"`.

- program-proposals: A pending program repair uses the committed program playback reference and its mapped 48 kHz program range in `next.verification_window`, with `clock: "program"`. The existing verification command takes milliseconds on that same clock for the referenced result.

- assembly-history: `project.program.history()` returns the same chronological rows as the `history` array in `cue history program`. Rows use `id`, `actor`, `reason`, `active`, `parent`, and `changed_scenes`, with scene references in `changed_scenes`.

- assembly-history: `project.program.at(ID)` returns the stored plan in the same editable shape as `project.program.edit()`. The chapter lookup uses a bare scene ID and the plan's override fields, preserving an explicit zero in `gap_before_ms` and leaving an absent gap out of the map. Merge the returned overrides into the current plan and use the existing staging and candidate calls to preview and propose the result.

- assembly-history: An unknown assembly edit ID returns `PROGRAM_EDIT_NOT_FOUND` with the ID as its subject and guidance to consult program history. A stale recalled dry pin uses the existing `INVALID_PROGRAM_PLAN` diagnostic and identifies the affected chapter.

- assembly-history: Chapter lookup includes the transition into that chapter and placements anchored to it. Absolute program placements are available through the complete plan.

- assembly-history: A catalog that saved only the active plan before assembly history can still use that plan. Its history starts with the first program edit committed after this change.

- deliver-lossless: The mastering profile uses `gain_db` and `peak_limit_dbfs`, both defaulting to zero. The hosted method accepts these fields in a dictionary and returns a listenable Audio value.

- deliver-lossless: The render manifest adds `gain_db`, `peak_limit_dbfs`, `pre_peak` and `post_peak`. Peaks use linear sample amplitude. Chapter artifact exports are slices of the mastered WAV, and the chapter manifest still identifies the input scene renders.

- deliver-lossless: Mastering diagnostics identify `program`. Invalid settings, including a nonfinite gain multiplier, use `INVALID_MASTER_PROFILE`. Full-scale overload uses `MIX_OVERLOAD`, and a lower ceiling violation uses `MASTER_PEAK_LIMIT`.

- deliver-lossless: Publish and show return the delivery's `ref`, media `digest`, `settings` and full render `manifest`. Project `history` lists registered delivery references in order under `deliveries`. Equivalent numeric settings reuse the fact for the same revision, and distinct ceilings remain distinct even when the output bytes match.

- deliver-lossless: Publishing a private render uses `RENDER_NOT_PUBLISHABLE`, a stale program render uses `STALE_PROGRAM_RENDER`, and altered WAV bytes reuse `RENDER_STORE_FAILED`. These diagnostics identify the supplied render reference.

- deliver-lossless: Publication checks the saved project revision and assembly inputs. Masters from before delivery registration need a fresh render to publish because their references lack a retained mastering receipt.

- deliver-lossless: Outstanding active-scene issues or missing current scene approvals return `PUBLICATION_BLOCKED` with the render reference as the subject. An unknown delivery reference returns `DELIVERY_NOT_FOUND`.

- delivery-handoff: `next` and `status` expose the saved master under `delivery` with `ref`, `digest`, `input_revision`, `duration_ms`, `stale` and runnable `listen_args`. The `next_args` field opens the first listen action in `next`.

- delivery-handoff: An unpublished committed master has a delivery review and decision reference without a publication event.

- delivery-handoff: The handoff keeps `approvals`, `open_issues` and `issue_outcomes` in their existing shapes and reports available named takes under `reusable_recordings` using their catalog fields.

- delivery-handoff: A stale delivery gives scene references and reasons in `affected_chapters`. A failed media check reports the delivery reference, code and recovery hint in `delivery_diagnostic`.

- delivery-handoff: Program decisions use the existing token and rationale conventions. `--actor producer` records the producer's reported choice with `agent_reported` attribution. `revise` reopens the decision, and `history delivery:ID` records the delivery's `input_revision` and WAV `digest` on each event.

- delivery-handoff: Delivery review uses stage `delivery` on the `program` clock and the existing compact pages with intersecting transitions in program frames. Project status includes delivery listening coverage in `review`, and `history delivery:ID` retains heard intervals under `observations`.

- delivery-handoff: `compare --term TEXT --delivery` uses the current saved delivery, and reel index source frames are absolute on the master. An intact confirmed line mapping is eligible for playback and a partially removed mapping needs fresh offsets.

- delivery-handoff: `--at SCENE:CUE:START_MS:END_MS` takes current chapter-local bounds. An explicit range outside its chapter returns `INVALID_TERM_SELECTOR` for the affected cue.

- delivery-handoff: A saved program keeps its delivery reference when it is published. When a committed program repair has a pending recheck, `next_args` opens that exact verification window and `delivery.listen_args` opens the saved master for review.

- delivery-handoff: A render saves confirmed chapter ranges with its receipt. For earlier receipts without that evidence, term playback uses explicit chapter offsets, and a changed revision with untracked inputs is reported conservatively as stale.

- named-recipes: The first line uses `# cue ` followed by a JSON object with integer `api_version` (currently `1`), `description`, `capabilities`, and an `arguments` map keyed by name. Each argument has `type` and may have `default`, `min`, or `max`. Without a default the argument is required, and numeric bounds are inclusive.

- named-recipes: Recipes read a global `args` dictionary. `--arg` splits at the first `=`, preserves string values verbatim, parses lowercase `true` and `false` as booleans, and binds `int` as a Starlark integer and `number` as a finite float. Invalid arguments return `INVALID_RECIPE_ARGUMENT` with the offending key in `error.subject`.

- named-recipes: `api recipes` lists registered recipes and `api libraries` lists current project library files, using `recipes` and `libraries` arrays of summaries with `ref` and `description`. `show` exposes metadata, `source` and its byte `digest`, with a pinned `dependencies` map from `project:lib/NAME.star` to byte digest for recipes.

- named-recipes: An apply receipt exposes `script_digest`, effective `arguments`, and the transitive `dependencies` map. Retries compare typed effective arguments, so argument order and explicitly passing a default leave request identity unchanged.

- named-recipes: Registration changes the named binding without advancing the production content revision. A named invocation reads the binding and its pins in the same catalog snapshot as its starting project state.

- named-recipes: The run program byte budget covers the entry script and each distinct imported library. Import traversal allows up to 128 nested libraries.

- safe-treatments: The caller may narrow hosted capabilities with a JSON array in `CUE_HOST_CAPABILITIES` supplied by the host environment lookup. An unset value preserves the default CLI grant.

- safe-treatments: The 256 KiB library limit counts the original bytes of each distinct direct or transitive dependency once. The separate program limit still covers the entry script and its dependencies.

- safe-treatments: `cue api treatments` documents the existing `audio.treat` callable. `cue show @builtin/review-joins` exposes its pinned recipe source and digest using the existing recipe inspection fields.

- safe-treatments: The built-in's preview returns one report containing the joins of the active scene performance edit in playback order, with its matching labeled audio handles in the same order. Each join reports its `start_frame` and `end_frame` and the audition's `output_start_frame` and `output_end_frame` on the 48 kHz edit clock, with equal join bounds for a plain cut.

- safe-treatments: A malformed caller grant returns `INVALID_HOST_CAPABILITIES`. A change to the caller's effective restriction changes the apply request identity, and a run without `project.read` returns an empty impact summary.

- safe-treatments: The built-in runs in preview mode and uses the existing 3,500 ms join audition window. New edits retain their splice boundaries, and earlier edits recover join positions from adjacent contributors in their stored timing map.

- save-working-copy: `cue show revision:NAME` reports the saved project's absolute root in `path`, which a caller can use as its working directory or pass to `--project`.

- save-working-copy: A retained direct audition can be replayed in the saved project through its original `audio:` reference during the original lifetime.

- save-working-copy: For change 0076, `cue budget` exposes `limit_micros`, `available_micros`, and `held_micros` as top-level integer USD micros, including explicit zeroes. `cue grant` exposes the issued grant in top-level `id`.

- save-working-copy: For change 0071, `cue estimate SCENE` exposes per-job quote information in `jobs`. Eligible rows include the submit-ready ID in `quote`, the compiled fingerprint in `request_digest`, the route in `provider` (such as `openrouter`), and the suggested hold in integer USD micros in `reserve_micros`.

- save-working-copy: For change 0077, passing a grant from another project to `cue submit` returns `GRANT_NOT_FOUND` with the supplied grant ID in `error.subject`.

- save-working-copy: A named copy lives at `revisions/NAME` beneath its parent. Names use the catalog ID format, and the copy has its own project marker and catalog.

- save-working-copy: Save copies verified retained media byte-for-byte into the child. A save without content edits preserves the captured content revision, and the child has a new project ID in every save.

- media-store: An attached project's `storage` inventory covers the related save family. It reports `logical_bytes` as the sum of recorded sizes across member paths, `distinct_objects` as the number of distinct recorded digests, and `shared_recovery_available` as a boolean.

- media-store: Each entry in `objects` gives the lowercase `digest`, recorded `bytes`, and the `path` relative to the original family root that `storage --export` accepts verbatim. Its `members` give each copy's `project` identity and a `path` relative to that project's root.

- media-store: `storage --verify` includes the full expected inventory even when it finds damage and gives `integrity` for both objects and members. Matching bytes are `verified`, absent paths are `missing`, bytes matching another inventoried digest at a member path are `substituted`, and other digest mismatches are `corrupt`.

- media-store: A detached project reports `shared_recovery_available: false` when it cannot reach the family store and continues to inventory and verify its local members.

- media-store: A save enrolls the verified audio paths captured from the parent and the retained audio created in the child. The family follows recorded save lineage at each project's named location, so a detached project carries its own enrollment.

- media-store: Issue playback links record the project ID and last known root. An explicit current root or a matching discovered project can replay the same citation after a move.

- render-reuse: Successful CLI program checks and renders report `cache.dry_hits`, `cache.dry_misses`, `cache.verified_bytes`, and `cache.dry_source_decoded_frames` for that invocation, outside the reproducible manifest. Verified bytes count reused artifact bytes, decoded frames count source or retained edit frames decoded to build dry chapters, and bypass counts each dry chapter as a miss with zero verified bytes.

- render-reuse: `cue cache` lists project-local dry artifacts under `entries`, with each artifact's `path` relative to the selected project root. `cue cache --verify` returns the expected inventory, labels each entry's `integrity` as `verified`, `corrupt`, or `missing`, and reports the total `verified_bytes` even when entries are damaged.

- render-reuse: The program dry cache key includes Cue's built-in renderer version and an optional renderer version tag from `CUE_RENDERER_VERSION` through the host environment lookup. The tag changes cache compatibility while leaving the audio and manifest unchanged.

- render-reuse: Cache entry paths identify 48 kHz stereo PCM16 artifacts and byte counts measure that stored PCM. Verification reconstructs the canonical WAV digest from the recorded frame count and the stored samples.

- incremental-ranges: Program checks, full renders and hosted program-candidate receipts expose `cache.reused_ranges` and `cache.recomputed_ranges`. Each range has half-open `start_frame` and `end_frame` bounds on the 48 kHz clock, local to the chapter when `scene` names a scene reference and absolute on the program clock otherwise.

- incremental-ranges: Hosted program-audition receipts expose `peak_retained_audio_bytes` as an integer byte count. The existing `CUE_HOST_LIMITS` keys `scratch_bytes` and `audio_frames` remain the controls for scratch and audition limits.

- incremental-ranges: Chapter-local ranges describe the mix before assembly. Absolute recomputed ranges cover transition overlaps, program placements, and a master gain change.

- incremental-ranges: The hosted scratch limit bounds retained working audio and audition windows. Temporary program-candidate PCM is bounded across a run by one stereo RIFF PCM extent.

- family-cache: Cache reports expose `scope` and `owner_project`. A connected copy reports `family` and the cache owner's project ID. The owner and a copy using local fallback report `local` and their own project ID. The existing inventory paths remain relative to the selected project.

- family-cache: A clear reports `local` and the selected project's ID because that operation is scoped to the selected project's replaceable cache.

- strategy-pins: `strategies` can list built-ins outside a project. Its `strategies` rows and the strategy-choice `next` receipt use `ref`, `layout`, `cost_basis`, `reference_requirements`, `limitations`, and `guidance`. `show strategy:ID` returns the full definition at the top level with its `ref`.

- strategy-pins: The JSON `version` is the definition format version, currently 1. The positive integer after `@` versions the named definition. Imports register project-local definitions under bare `NAME@N` IDs and resolve the input file from the caller's directory.

- strategy-pins: Routes use `adapter`, `via`, `model`, `supplier`, and `template`. The adapters are `seed-scene`, `drama`, and `seed-sound`. Templates use literal `{{field}}` placeholders. The offline fixtures use the model IDs from the wire-inputs change and the supplier identifiers `bytedance` and `fish-audio`.

- strategy-pins: An equivalent definition imported under the same ID is idempotent. Invalid definitions and IDs return `INVALID_STRATEGY`. Attempts to replace a registered definition or built-in return `STRATEGY_VERSION_CONFLICT` with the versioned ID as the subject.

- strategy-pins: Strategy impact uses the existing recording dependency report and exposes missing bindings in `impact.missing_bindings` with `scene`, `job`, `voice`, and `field`. Scene and voice use catalog references. A missing Drama voice binding reports `fish_id` and can be supplied after selecting the strategy.

- strategy-pins: Registering a strategy version adds it to the project's catalog at the current content revision. Selecting a different version changes the content revision.

- strategy-pins: Strategy impact reports an absent or withdrawn Seed generation permission under `generation_reference`. Layered sound cues still have local recording jobs when their optional generation route is absent.

- seed-direction: The CLI inspection receipts and compile file expose ordered `jobs` with bare `job` IDs. `plan` exposes `request_digest`. `prompts` exposes `prompt` and ordered `references` with `slot`, bare `voice`, and WAV `digest`.

- seed-direction: The compile file also includes `via`, `model`, and a base64 WAV `data` field on each reference. An occupied destination uses `EXPORT_EXISTS`.

- seed-direction: `production.compile(scene)` returns ordered request values. Each `request.summary()` exposes `job` and `request_digest`.

- seed-direction: For a turn with inline acting tags in its delivery, the delivery can supply the directed line and its spoken projection must match the canonical line. A delivery can also be a plain instruction for the whole turn.

- seed-direction: Explicit foreground beat starts that reverse cue order are ambiguous. An ambience bed may span foreground cues. An invalid beat or direction uses `INVALID_SEED_DIRECTION` with the affected cue ID.

- seed-direction: Missing generation eligibility uses `GENERATION_REFERENCE_REQUIRED`. Missing, mismatched, or silent retained media for an active binding uses `INVALID_GENERATION_REFERENCE`. Both identify the affected voice.

- seed-direction: Cues without explicit starts appear in order without inferred timestamps. Compiling a ready scene pinned to a layered strategy returns `COMPILE_STRATEGY_UNSUPPORTED` with the scene ID.

- drama-and-sound: The Drama performance exposes ordered `turns` in prompts and the compile export. Each turn has `voice` holding the card's `fish_id` and `text` holding the full directed model input. Seed sound jobs use the existing `prompt` field.

- drama-and-sound: Invalid Drama direction or ambiguous foreground beat order returns `INVALID_DRAMA_DIRECTION` with the affected cue ID. An unbound speaking voice returns `FISH_ID_REQUIRED` with the voice ID.

- drama-and-sound: Layered compilation returns the performance first, followed by sound jobs in cue order for cue kinds with a configured route.

- drama-and-sound: A Drama template receives bracketed card direction and bracketed whole-turn delivery. For inline delivery, the reading carries the acting tags and the delivery field is empty.

- direction-guides: Context exposes adapter instructions and examples as `direction_guide`. The existing `guidance` field continues to carry the pinned strategy's coaching.

- request-reuse: Receipt input uses `request` for one full job object from the compile export, `provider` for its provider route, and `audio_sha256` for the original recording bytes. A mismatch returns `INVALID_RECORDING_RECEIPT` with the take reference as subject, and take history exposes validated receipt summaries under `receipts` with `request_digest`, `provider`, and `audio_sha256`.

- request-reuse: For compiled jobs, plan and check expose `request_digest` and `request_status` with values `matched`, `missing`, `stale`, `invalid`, or `unassessed`. A matched row gives `request_take`, which can identify an earlier take or one from an identical job in another scene while `check` continues to report the local selection and its integrity in `take` and `status`.

- request-reuse: Impact recording rows expose `before_request_digest` and `after_request_digest` when the respective request compiles. Generation attachment and withdrawal results expose the usual `impact` object with the affected speaker references in `affected_voices`.

- request-reuse: An imported receipt must match the take's current compiled job at binding time. An identical import reuses the history entry and preserves the content revision.

- request-reuse: When several intact takes match, prefer the selected take and then the earliest validated matching receipt.

- script-forecast: The forecast lists active `scenes` in playback order and priced `jobs` within each scene in performance and then cue order. Scene rows use the `scene` reference, `draft`, and `known_micros`.

- script-forecast: Priced job rows use `estimate_micros`, `reserve_micros`, and a `basis` of `duration` with `duration_ms` or `utf8_bytes` with `utf8_bytes`. The historical Seed preset uses the same 2,500 micros per second for performance and isolated sound jobs.

- script-forecast: The project receipt uses `known_micros`, `total_micros`, and `unknown_jobs`. An incomplete total is omitted or null. Independent priced jobs still contribute when another job in their scene is blocked.

- script-forecast: `blocked_scenes` entries identify `scene`, `job`, `subject`, and `reason`. `missing_bindings` uses the existing strategy impact entries, and `exclusions` includes `cast`, `tests`, and `retakes`. The `rate_preset` label identifies the rates as offline and historical.

- script-forecast: The forecast follows the saved chapter order when present and appends newly active chapters in source order. Isolated jobs participate when the pinned strategy configures their generation route.

- script-forecast: Seed counts words with the transcript tokenizer after applying pronunciations and removing acting tags. Drama uses an empty card direction for a directed draft line whose voice is still unassigned.

- script-forecast: A Seed job whose estimate or suggested hold would exceed the integer USD micros range is blocked. An overflowing project subtotal returns `SCRIPT_FORECAST_RANGE`.

- recording-quotes: Scene estimates list performance and configured sound jobs in cue order. `action` uses `record` for fresh work, `reuse` with `request_take` for a verified match, `duplicate` for repeated fingerprints, `blocked` for unresolved inputs, and `unpriced` for a compiled request whose historical price cannot be represented. Use `reason` on blocked and unpriced rows.

- recording-quotes: Keep the historical `basis`, `estimate_micros`, and `reserve_micros` on priced rows, including matches and duplicates. The estimate's `new_estimate_micros` and `new_reserve_micros` sum only fresh priced work, including an explicit zero when no such work exists. An unpriceable amount is null or omitted and an unrepresentable price cannot produce a purchase quote.

- recording-quotes: Group duplicates by exact request digest in an estimate. The first occurrence owns any new quote, later duplicates may refer to that same quote, and a verified match from any scene needs no new quote.

- recording-quotes: `show QUOTE` returns the frozen job summary at the top level with the original `quote` and `expires_at` in Unix milliseconds. Use `applicability` values `applicable`, `stale`, and `expired`, and return scene estimate `next_args` on stale or expired quotes. A quote expires when the supplied clock reaches its deadline, and an unrelated listening-only change does not stale matching inputs.

- recording-quotes: The hosted `production.quote(request).summary()` uses the same job summary. A quote for staged request inputs reports `applicability: "preview_only"` with guidance to commit and refresh, has no submission ID, and exposes the usual run impact in the receipt.

- recording-quotes: Recording quote IDs are scoped to their issuing project and expire one hour after issuance on the host clock.

- recording-quotes: A draft scene estimate lists its configured jobs as blocked until the scene is ready. It includes any historical pricing that can already be calculated.

- casting-auditions: `cue cast` uses the recording quote summary fields and puts the duration warning and line suggestion in `guidance`. `cue show QUOTE` for a casting quote adds the exact frozen compile-format job under `request`, which also serves as the model-input object in an offline receipt.

- casting-auditions: Reject empty or overlong audition lines as `INVALID_AUDITION_LINE` with the cue ID. Reject a non-audition quote on audition import as `INVALID_AUDITION_JOB` with the quote ID, and an out-of-range decoded reference as `INVALID_REFERENCE_DURATION` with the take reference.

- casting-auditions: A verified audition import returns its `take:` reference in `ref` and its `job:` reference in `job`. A reference made from it reports `source_take` and `source_job` alongside the existing original and derived audio digests. `cue reference take:ID --voice ID --purpose listening` attaches a local comparison from the retained audition.

- casting-auditions: Hosted generation apply takes explicit caller permission via `--permit-generation VOICE=take:ID`, scoped to that voice and verified take. Preview can stage the assignment without permission, and listening-purpose apply needs no generation permission.

- casting-auditions: Casting uses the pinned Seed route when available. Layered strategies use their Seed effects or ambience route, and casting otherwise uses the bundled OpenRouter Seed route.

- casting-auditions: An offline import records one verified result per quote. An identical retry reuses the original take and job. Exact receipts for prior quotes remain valid evidence of a completed audition after the quote becomes stale or expires.

- pronunciation-auditions: A line test uses the recording quote fields and Seed duration basis with at most 25 spoken words, plus `canonical_text` for the unchanged cue, `excerpt` for a term selection in canonical spelling, `spoken_text` for the glossary-applied selection, and `optional: true`. `cue show QUOTE` exposes the frozen compile-format request for an offline receipt, and `cue import audition` accepts that receipt as pronunciation test evidence.

- pronunciation-auditions: Term selection uses the existing exact whole-phrase rules. A missing occurrence returns `TEST_TERM_NOT_FOUND` and points to `terms --find`, while `AMBIGUOUS_TEST_TERM` points to a uniquely identifying phrase with more context. Both identify the cue.

- pronunciation-auditions: Estimate and recording review expose `pronunciation_checks` grouped by term. The `evidence` entries identify bare `voice`, retained `take`, `kind` (`audition`, `test`, or `matched_take`), and runnable `compare_args`. Each check lists `uncovered_voices` and at most one optional suggestion per uncovered speaker in `suggested_tests`, with `voice` and `test_args`.

- pronunciation-auditions: Record a scoped exception with `cue terms --note TERM --voice ID --reading TEXT --reason TEXT --evidence take:ID [--supersedes NOTE]`. The response returns the saved `note` with its ID and the scoped `affected_cues` in scene and cue order. A successor references a current note for the same voice and term.

- pronunciation-auditions: Lookup and term comparison return current `intentional_variants` alongside `unreviewed` cue identities. Lookup also returns `prior_variants` with the original reasons and evidence.

- pronunciation-auditions: Recurring checks look for glossary entries, scoped notes, terms named in retained tests, and inventory suggestions that occur in the estimated or reviewed scene and are spoken by at least two voices across active scenes.

- pronunciation-auditions: A matched performance with timed evidence opens `cue compare --term TERM --take take:ID` against the retained take's script. If the occurrence has no usable timing, the link opens ordinary playback of that take.

- pronunciation-auditions: Pronunciation notes preserve the content revision. Their evidence must be an intact take associated with the term and speaker through a performance script or retained audition inputs.

- wire-inputs: The wire file retains project and revision identities and the ordered `jobs` array. Each job has `job`, `request_digest`, `via`, and a JSON object in `body`. fal jobs also carry the endpoint in `endpoint`.

- wire-inputs: `cue compile QUOTE --wire --out NEW.json` uses the existing quote ID to export one frozen casting audition or pronunciation test job.

- wire-inputs: Quote expiry governs submission eligibility. A local wire export can inspect frozen inputs after expiry and requires the pinned pronunciation WAV to match the voice's current generation permission.

- provider-prices: The lookup works without a project and uses the models supported by Cue's current strategy routes. The OpenRouter catalog request is anonymous even when `OPENROUTER_API_KEY` is set.

- provider-prices: The receipt identifies the `provider` and lists remote `rates` with `model` for OpenRouter or `endpoint_id` for fal, plus `currency`, `unit`, and `unit_price` in currency units. The separate `offline` object gives the historical `rate_preset`, `seed_micros_per_second`, and `drama_micros_per_utf8_byte`.

- provider-prices: Pricing errors identify the provider in `error.subject`. Missing fal credentials point to `FAL_KEY`, and missing catalog entries identify the model or endpoint to check. A lookup reads at most 1 MiB of response data plus one byte to detect overflow, with a five-second deadline through the body read.

- spend-policy: The budget receipt uses top-level `confirmed_micros`, `overrun_micros`, `pending`, and `unreserved_unknowns` alongside the existing limit, held, and available field decisions. Pending counts unsettled attempts, unreserved unknowns counts those without a hold, and overrun sums the excess of settled charges over their respective holds.

- spend-policy: Spend operations preserve the content revision. Issuing a grant leaves the available balance and job ledger intact. Available micros floor at zero after deducting confirmed charges and outstanding holds from the limit.

- spend-policy: The grant receipt identifies the project and returns `id`, `request_digest`, `provider`, `reserve_micros`, `reason`, `expires_at` in Unix milliseconds, and the quote's ordered `references` with a separate `permission_revision` on each. Grant deadlines use RFC 3339 UTC input and are exclusive. Submission at an expired grant's deadline reports `GRANT_EXPIRED` with that grant ID as the subject.

- spend-policy: `cue estimate SCENE --unknown-rate` lets a caller treat otherwise eligible exact requests as having no usable price, while ordinary estimates keep their historical pricing and out-of-range requests stay ineligible. Grants for these quotes require `--ack-unknown-rate` and a positive explicit reservation.

- spend-policy: `cue jobs` exposes the project's attempts in `jobs`. Each attempt has its showable job reference in `ref`.

- spend-policy: A known-rate grant requires a reservation at least as large as the quoted estimate. The larger suggested hold remains advisory. The project must have a positive limit and enough available funds for the requested reservation when the grant is issued.

- spend-policy: A retained quote with attachments and no permission revisions must be refreshed before it can authorize a purchase.

- openrouter-submit: An outstanding grant issued under delegated policy requires renewed producer authorization after the project switches to consultative policy.

- openrouter-submit: `cue jobs` and `cue show JOB` expose `status`, with `ready` for a verified delivery. Job detail retains `job`, `provider`, `request_digest`, and `estimate_micros`, and links the playable result in `take`. `generation_id` is a string when the response includes `X-Generation-Id` and JSON null when it omits the header.

- openrouter-submit: A submitted job starts as `reserved` and records `failed` when transport or delivery fails. Its hold stays pending until reconciliation, and the same quote or grant cannot create another attempt.

- reservation-races: Replaying a retained provider job requires a quote and its matching project-local grant. The replay uses the live project revision and the original job fields, including a retained failed status, even after the quote or grant deadline.

- reservation-races: A damaged provider delivery returns `RECORDING_RECOVERY_REQUIRED` with the retained job as its subject. A new order blocked by unsettled costs without holds returns `UNRESERVED_PROVIDER_COST` and points to the budget and job ledger.

- interrupted-orders: `cue jobs` exposes an ambiguous delivery as `status: "uncertain"`. Failed exchanges retain the submission diagnostic in `failure_code` and the observed response code in `http_status` when a response exists. When an interrupted order is the next recording task, `cue next` offers `recover JOB` in `next_args`.

- interrupted-orders: Successful `cue recover JOB` returns the retained job detail as `cue show JOB` does. An incomplete or inconsistent delivery returns `RECORDING_RECOVERY_REQUIRED` with the job reference as the subject and a corrective hint.

- interrupted-orders: An observed HTTP 4xx or 5xx records a failed exchange and leaves its hold pending. The recording handoff matches interrupted attempts by the current request fingerprint of the next missing job.

- settle-charges: A settled `jobs` row exposes integer `charge_micros` and `overrun_micros`, including explicit zeroes. An unsettled row has no confirmed charge.

- settle-charges: Repeating a manual charge with the same verified amount and reason succeeds without a second ledger entry. A settled `sync-cost` succeeds without credentials, and `sync-cost` for a recovered job with no generation ID offers `cue charge` with that job's reference.

- settle-charges: OpenRouter billing accepts a JSON number or a string using JSON number syntax, including decimal exponent notation. Both the charge and the confirmed project total must fit in signed 64-bit micros.

- pending-billing: A pending batch returns job rows in `settled`, `skipped`, and `outstanding`. `settled` lists newly confirmed charges, `skipped` includes previously settled jobs and jobs without an eligible remote ID, and `outstanding` lists every still-unsettled job, including those skipped for manual settlement. An individual lookup failure or a batch deadline still returns the partial receipt.

- pending-billing: `project.budget()` returns the budget fields as a dictionary and `project.jobs()` returns the ledger rows in recorded order. `cue next` exposes the corresponding `budget` and `jobs` under `billing` when there is billing activity, alongside the production handoff.

- pending-billing: Unsettled job rows in hosted and resume summaries expose scoped `next_args`. Use `sync-cost JOB` for a remote lookup and `charge JOB <micros> --reason <verification reason>` when manual settlement is required.

- pending-billing: The batch accepts whole seconds for `--wait` and defaults to zero. Timed batches make an initial pass in ledger order and pause 250 ms between retry rounds, with HTTP 500, 502, 503, and 504 treated as transient server errors.

- pending-billing: Batch receipts list jobs in ledger order and include the latest lookup diagnostic for each outstanding job whose lookup failed.

- fal-queue: Poll returns the retained job with local status `queued` during both `IN_QUEUE` and `IN_PROGRESS`.

- replacement-loop: `next` exposes the active regeneration under `regeneration`. Issue detail uses the same object to link the bare `issue` ID, the `issue_version` of the regeneration choice, `prior_take`, and, as they become available, `request_digest`, `grant`, and `replacement_take`. `incremental_cost_micros` is the confirmed charge for the retake alone, including an explicit zero after a zero settlement.

- replacement-loop: Once the alternative arrives, `next_args` opens `takes SCENE --compare` with independently bounded prior and replacement windows in that order. After the comparison, a reported producer `decide issue:ID accept` at the current issue version can supersede the regeneration choice and retain the prior selection, with its own rationale and recheck.

- replacement-loop: Cue binds a new grant to the active regeneration choice when the grant is issued. Under delegated policy, the producer can confirm an agent's preparatory choice at its current version while retaining the original request as the baseline.

- replacement-loop: The comparison previews up to 3,500 ms of the cited passage. The replacement excerpt starts at the corresponding elapsed time when it fits and moves earlier as needed on a shorter recording.

- operational-resume: `next` returns `actor`, `reason`, and a compact `open_categories` array. Use `billing`, `editorial`, `choice`, `verification`, `production`, and `approvals` for outstanding categories. Choice and verification share a priority.

- operational-resume: `context SCENE` uses `missing_inputs` to identify the affected cue and required field. Its `review` entries carry the media stage, clock, and sample rate for frame coordinates. Raw recordings use `clock: "source"` and `source_sample_rate`. Related reviews use the existing `approvals` shape.

- operational-resume: Targeted help appears in `learn` as help topics or complete `cue help` commands. Project `status` and a scene's `context` use the existing `billing` shape when applicable. A retired scene's attempts remain visible in project billing.

- operational-resume: Read-only resume actions carry an absolute project directory and `--expect PROJECT REVISION`. A mismatch returns `STALE_RESUME_REVISION`. Delivery playback links use retained delivery references so earlier masters stay addressable across content revisions.

- agent-discovery: Workflow help uses the command-help `examples` format for literal sample invocations. The sample production uses scene `01`, dialogue cue `opening` with the phrase `river gate`, and sound cue `bell`. The timing example gives both raw positions, and the preservation example names the current performance. Commands that need a live issue version, render reference, or job reference explain how to obtain the value.

- agent-discovery: `cue api all` indexes the embedded preview examples as `examples.repair`, `examples.recurring_sound`, and `examples.voice_attachments`. Help for `issue`, `reel`, and `reference` links to the respective API topic, which gives the runnable `args` and `stdin` and describes the synthetic prerequisites in `requires`.

- agent-discovery: The repair example uses a synthetic performance in scene `01` and returns three individually labeled options with matching summary labels. The recurring sound example uses one dry `bell` asset and auditions the same sound in `Sorting Office` and `Open Pier` with distinct treatment based on the scenes' location metadata.

- agent-discovery: The voice attachment audit reports the selected takes with superseded attachment digests in `outdated` and local takes without a request receipt in `unassessed`. Evidence identifies the scene and take, and outdated rows include `used_digest` and `current_digest` for the audited `voice`.

- agent-discovery: The attachment audit uses the most recently bound receipt when a take has several. It shows the first 20 rows per category in scene order and includes the full counts.

- delivery-audit: Audit the saved delivery selected by the handoff. Return its verification in `master`, with `status: verified` for intact bytes, and ordered `chapters` with manifest bounds, hashes, `artifact_digest` and `selected_takes` in job order using the recording and request-match fields from take inspection and scene checks.

- delivery-audit: Only `--cold` adds `cold` with the recomputed digest, frames and chapters using the saved mastering settings and current committed inputs. Report `reproduced` for an exact match even if a saved output is missing, and expose the actual new digest and frames if the selection has changed.

- delivery-audit: Use `review` with half-open `heard` and `uncovered` frame intervals, `approvals` with the attributed decision when present, `open_issues` for unresolved evidence and `repairs` with the applicable resolution, prior choices and verification. Pending approval and partial review are independent of technical findings.

- delivery-audit: Report `billing.budget` and `billing.jobs` using the ledger fields, adding `billing_state` to distinguish `missing_generation_id` from `settled`. Each finding in `findings` identifies its target and recovery hint, using `MISSING_CHAPTER` for the chapter artifact, `ALTERED_SOURCE` for the take, `OBSOLETE_SELECTION` for the scene, `STALE_APPROVAL` for the decision target and `OUTSTANDING_HOLD` for the job.

- delivery-audit: Inspect the latest saved render, including an unpublished master or a missing output. Report technical failures with a nonzero exit and retain the full report. Stale approvals and billing holds supply separate recovery actions without making intact audio fail verification.

- delivery-audit: Keep the take references used to render each chapter in the receipt. Show them in `rendered_takes` alongside the current selections so a changed recording can be traced.

- reorder-failed-request: billing-lookup: A fully read HTTP 404, a valid response with no billing record, or a matching billing record with an unusable cost enables manual settlement. An intervening failed lookup clears that eligibility while the job remains unsettled.

- reorder-failed-request: recording-quotes: Exact duplicates of a pending request each identify the same attempt. A queued job or a job with retained delivery evidence can still block a new quote after its charge is settled.

- fal-terminal-states: If multiple attempts tied to the same regeneration choice deliver recordings, the first verified delivery remains linked to that choice. Each later delivery remains available as a separate take.

- catalog-version: The first versioned catalog uses schema version 1.

- loudness-report: `cue check program` accepts the same optional plan, gain and sample peak ceiling as `cue render program`. Its next action carries those arguments into render.

- loudness-report: Loudness is saved with the render and excluded from artifact and delivery identities, so measuring an existing master does not create a second delivery for it.

- loudness-target: The master loudness report retains extra true peak precision when rounding to tenths would display a compliant measurement above a fractional ceiling.

- listen-to-file: Cache playback by WAV digest and refresh its one-hour lifetime on each return. Handle time ranges remain relative to the excerpt and continuations retain the project override.

- mcp-listen: Return the command JSON without its terminal newline. Attach audio directly from the per-call playback writer so the server never follows arbitrary file URLs from project data.

- recorded-scene-choice: Check the current cast and selected recordings in the write transaction. Notes leave the last verdict in force. A retake choice applies to the bound pair, including a named restoration when the original has a different script.

- script-scene-document: The script document includes empty lists for cues and turns so a script can append to either in a new draft. As in the stored JSON, an empty list and an omitted list describe the same scene.

- script-time-room: Hosted source is capped at 1 MiB. The interpreter uses a four-million-step budget and requests cancellation after 15 seconds.

- script-time-room: A command waits up to 20 seconds for a catalog that another process is using.

- current-seed-supplier: current-seed-supplier: Version 1 keeps `bytedance`. The supplier is part of each request digest, so changing it in place would mark finished recordings as changed.

- current-seed-supplier: current-seed-supplier: Cue warns about a version 1 Seed quote and does not block it. Cue cannot check offline whether OpenRouter would accept the order.

- provider-reasons: provider-reasons: `failure_reason` is the provider's text, not advice from Cue. Help for `jobs` says so.

- voice-limits-first: voice-limits-first: The estimate checks the number of voices only. The length and size of a fal reference are still checked by `compile --wire` and `submit`, which refuse them without a request or a hold.

- voice-limits-first: voice-limits-first: The limits come from `providers`, so `cue` has no copy of them.

- settle-after-lookup: settle-after-lookup: Billing guidance and `charge` use the same retained lookup result, so Cue offers `charge` exactly when it would accept one.

- outside-charges: outside-charges: The amount is what the caller reports after checking with the provider. Cue does not look it up.

- outside-charges: outside-charges: A saved copy doesn't inherit outside charges, just as it doesn't inherit other spending.

- short-next-approvals: short-next-approvals: This changes the default output of `next` instead of adding a compact option, because an agent that doesn't know about the option would keep cutting the output.

- export-take: export-take: Cue does not convert the recording or change the file extension. `format` says whether the file is `wav` or `mp3`.

- assembly-walkthrough: assembly-walkthrough: The guide places the bell by its time in the program, worked out from the length of scene `01`. This needs no digest pins. The script starts from the original takes, so it can be repeated.

- job-owns-charge: The job's own record wins because it has the hold, the request and a cost that Cue can look up. The outside amount is only what the caller reported.

- render-without-blocking: render-without-blocking: Longer waits are not the fix. The time needed grows with the length of the program, and any fixed limit can be passed.

- render-without-blocking: render-without-blocking: Saving a finished render still needs the catalog for a moment, like any other write.

- withdraw-heard: withdraw-heard: Withdrawing works even if the audio is missing or altered, because it removes a claim and doesn't make one.

- withdraw-heard: withdraw-heard: Cue still accepts a report for a whole take. It can't tell what the caller heard, and a short take is often heard in one go.

- case-variants: case-variants: Cue doesn't apply a reading to other spellings by itself, because `US` and `us` are different words.

- show-version: show-version: Cue uses the build information that Go already puts in the program. The release files need no change.

- show-version: version-help: `cue version --help` takes the command-help route and agrees with `cue help version`. Extra arguments to the version-reporting forms fail with `USAGE`.

- cast-for-role: cast-for-role: An audition for a role belongs to the voice card. It isn't stored as a hidden scene, because scenes feed the forecast, readiness and the program.

- cast-for-role: cast-for-role: There is no new comparison command. Attach the candidates with `reference take:ID --voice ID --purpose listening`, then run `compare ID --level-match`.

- cast-for-role: cast-for-role: The list leaves out quotes that were never ordered. They expire after an hour and hold no audio.

- plan-remaining: plan-remaining: The plan issues no quotes. A quote lasts an hour, and a long production takes longer than that to authorize and record.

- plan-remaining: plan-remaining: Ordering several scenes with one command is a separate change. It would spend money, and a plan used on a real production will show what it has to handle.

- plan-remaining: Before setup, a covered draft has a blocked performance job. Sound jobs enter the plan once setup freezes the strategy that defines their routes.

- anchor-to-finish: anchor-to-finish: The value is `finish` because layered drafts already use `start` and `finish`.

- anchor-to-finish: anchor-to-finish: The mix plan file proposed in #51 is left out. Scripts already set scene gain, fades, gaps, placements and the loudness target, and a second format would have to repeat their rules.

- program-mix-help: program-mix-help: The JSON plan stays limited to gaps. One place for the rest of the mix keeps its preview, history and undo the same for every edit.

- program-mix-help: program-mix-help: There is no compact mode for `status`. A script query returns only what the caller asks for, and a new mode would need its own rules for what to leave out.

- final-pause: final-pause: The limit is half of the requested time because a generated performance doesn't time a pause exactly. The report gives both numbers, so a director can apply a stricter one.

- final-pause: final-pause: A transcript isn't used as evidence. Its segment times are estimates, and a segment often runs past the last word.

- storage-totals: storage-totals: There is no new cleanup command. The render cache is the only part that Cue can always rebuild, and it already has one.

- script-runtime: script-runtime: Cue doesn't store a target length. The brief can state one in its own words, and the producer decides whether a longer program is acceptable.

- verify-originals: verify-originals: The program audit doesn't change. It answers whether a delivery is sound, and a lost alternate take doesn't affect that.

- find-scripting: find-scripting: Built-in recipes have their own field, so a script that reads `recipes` still gets only the project's own.

- runtime-current-take: @spec(CUE-365) The length comes from the current take, edit and placements, as in the program, because a saved mix isn't rebuilt when another take is selected.

- pause-ignores-music: @spec(CUE-354) An ambience cue after the pause still cancels it, because an integrated recording includes ambience.
