---
depends_on: []
id_prefix: CUE
name: cue
---

# cue

## Specs

### CUE-001
For an absent child of an existing directory, `cue init PATH` MUST return exit 0 with nonempty string fields `project` and `revision`, create a readable JSON object at PATH/.cue/project.json and leave an immediately discoverable production. Two creations MUST yield different project identities. Repeating init on that production MUST return nonzero with `error.code` equal to `PROJECT_EXISTS` and preserve its identity and revision.

### CUE-002
In a production awaiting its source, `cue next` MUST return exit 0 with the same `project` and `revision` as initialization, `stage` equal to `source`, a nonempty `guidance` string and `next_args` equal to ["import","source","PATH","--id","story"]. PATH is a placeholder for a file supplied by the agent. Reopening in a new invocation MUST preserve that result without advancing the project.

### CUE-003
For `next`, Cue MUST choose the closest .cue/project.json from the physical working directory upward, including the current directory. An inner intake MUST win over an outer one. A leading `--project PATH` MUST instead choose exactly that root, resolving relative PATH from the caller's directory, even inside a different project.

### CUE-004
When no marker exists, or an explicit root lacks a marker even when an ancestor has one, `next` MUST return nonzero with `error.code` equal to `NO_PROJECT` and an `error.hint` containing `--project`. When the selected marker contains malformed JSON it MUST instead return nonzero with `error.code` equal to `INVALID_PROJECT`. Neither failure may create a project, repair a marker or fall back to another production.

### CUE-005
In an empty production, `cue import source PATH --id story` MUST read a nonempty UTF-8 file relative to the caller for a relative PATH, including with an explicit project in another directory. It MUST return exit 0 with the selected `project`, a changed nonempty string `revision`, `ref` equal to `source:story` and `sha256` equal to the lowercase SHA-256 hex digest of the exact input bytes. Its result MUST omit the source text.

### CUE-006
After import, `cue show source:story` MUST return exit 0 with the same project, revision, ref and sha256 plus `text` containing the exact imported string, including Unicode and original line endings. This MUST remain true after moving or replacing the external file and reopening Cue.

### CUE-007
With only the story imported, `cue next` MUST return exit 0 with the current project and revision, `stage` equal to `brief`, and `guidance` asking for the intended adaptation approach and audience. It MUST omit the source text and MUST NOT require a provider or strategy selection.

### CUE-008
An import of a missing, empty or invalid UTF-8 file into an empty production MUST fail with nonzero exit and `error.code` equal to `INVALID_SOURCE`. Attempting to replace an imported story with different valid bytes at the same ID MUST fail with nonzero exit and `error.code` equal to `SOURCE_EXISTS`. These failures MUST preserve the previous revision, next step and any stored story.

### CUE-009
For a supported WAV, `cue probe FILE` MUST succeed with exit 0, numeric fields `sample_rate_hz`, `channels`, `frames` (per channel), `duration_ms` (rounded upward to the next integer when fractional) and `sha256` containing the lowercase SHA-256 hex digest of the entire file. Skip ancillary RIFF chunks using their declared lengths and odd-length padding. The result MUST omit sample arrays and encoded audio.

### CUE-010
Probe MUST resolve relative FILE from the caller, work outside a project and inside one with malformed project metadata, and leave the input bytes and directory contents unchanged.

### CUE-011
For a truncated data chunk, a partial final frame or non-WAVE bytes, probe MUST return nonzero with `error.code` equal to `INVALID_AUDIO` and no frame count. A missing file MUST instead return nonzero with `error.code` equal to `AUDIO_NOT_FOUND`.

### CUE-012
`cue brief` with one or more pairs of --approach, --audience, --sound or --strategy and a value MUST save supplied fields together, preserving omitted fields and the story. A changed brief returns exit 0 with project and a new revision. `cue show brief` MUST reopen the current project, revision and a brief object with the saved strings under the flag names without dashes.

### CUE-013
Until scripting, next MUST return the current project, revision and next_args for brief with placeholders for the current unanswered question. Ask for missing approach or audience at stage brief before asking for strategy. With both known and no strategy, stage strategy MUST explain in guidance that integrated keeps one performance together and layered allows independent sound changes. With all three answers, stage scene MUST guide the director to prepare a voice and script. Sound is optional.

### CUE-014
A blank answer, unknown flag or strategy other than integrated or layered MUST fail with nonzero exit and error.code INVALID_BRIEF, preserving the entire brief and revision.

### CUE-015
`cue export brief PATH` MUST write readable Markdown at a new caller-relative path containing the project, revision, source:story and all saved answers, returning exit 0 without changing revision. An existing file MUST be preserved with nonzero exit and error.code OUTPUT_EXISTS.

### CUE-016
After approach, audience and strategy, `cue scene JSON` MUST save a scene with id, voice (id, name and optional character) and ordered nonempty cues (unique id, either speaker matching the voice and text with optional direction, or sound alone). Values are nonblank strings. Success returns exit 0 with project and new revision. `cue show scene` MUST reopen that version with the exact scene object under scene, preserving the original story separately.

### CUE-017
Before scripting, scene-stage next MUST give runnable next_args for scene with an example including speech and sound. After saving and before take import, next MUST return stage take, current project and revision, scene_id, ordered cue_ids and next_args ["import","take","PATH"].

### CUE-018
Malformed JSON, duplicate cue IDs, unknown speaker, ambiguous speech plus sound or empty cues MUST fail with nonzero exit and error.code INVALID_SCENE. An incomplete brief MUST yield BRIEF_REQUIRED and a second valid scene SCENE_EXISTS, both nonzero. Failures MUST preserve revision, guidance and any saved scene.

### CUE-019
`cue import take PATH` MUST store the caller-relative recording independently, returning exit 0, project, new revision, ref take:performance, origin external and all probe fields. Before notes, next MUST include project, revision, ref, sha256, scene_id, ordered cue_ids, coverage unknown and next_args ["review","take:performance","0","END","--out","PATH"] with END capped at ten seconds, stage review. With an active edit instead use stage edit, edit_frames and raw_next_args for that raw page.

### CUE-020
`cue review take:performance FRAME END --out PATH` MUST create a new caller-relative WAV with exactly the requested source frames at original rate and channels, surviving replacement of the import input. Return exit 0, project, revision, source sha256, ref, stage raw, nonempty label, start_frame, end_frame, path and, if more remains, next_args continuing at END for up to ten seconds. Retrieval MUST leave next unchanged.

### CUE-021
Missing and malformed imports MUST use probe errors. Empty recordings return INVALID_AUDIO and replacing a saved take returns TAKE_EXISTS. Empty, reversed, nonnumeric, negative, past-end or over-ten-second ranges MUST return INVALID_RANGE without creating output. Existing output returns OUTPUT_EXISTS without overwrite. All failures return nonzero with error.code and preserve next and any stored take.

### CUE-022
`cue review take:performance --heard START END --note TEXT --revision REV` from review note_args MUST record the listener's nonblank observation at the current revision without changing it. Return exit 0 with project, revision and source sha256. Reopened next MUST include that identity and last_note with start_frame, end_frame and text for the latest report on this revision. Earlier revisions give no coverage.

### CUE-023
For reported ranges next MUST return heard_frames counting the union once, coverage partial and review next_args from the earliest gap to the next covered frame, ten seconds or EOF, whichever comes first. Full coverage gives coverage complete, no next_args and guidance separating approval. With active edit use raw_next_args instead for raw gaps only, reserving next_args for the edit. Retrieval MUST leave reported progress unchanged.

### CUE-024
A stale revision MUST return STALE_PROJECT. Negative, nonnumeric, reversed, empty or out-of-bounds intervals return INVALID_RANGE. Whitespace-only text returns INVALID_NOTE. All three diagnostics MUST be in error.code with nonzero exit and preserve next.

### CUE-025
After take import, `cue show notes` MUST return exit 0, project, revision, ref, sha256 and notes in report order for only the current revision and take, empty when none. Include start_frame, end_frame and text per note. With reports, next MUST point to cue show notes without embedding the entire history. Reading MUST preserve next.

### CUE-026
`cue help` and `cue --help` MUST return exit 0 with a guidance string outside projects and inside a malformed project without modifying files. Explain init and next, --project, next_args placeholders, brief and scene discovery, PCM WAV take import, review frame units and exclusive end, listening before reporting via note_args and how to retrieve notes.

### CUE-027
When discovery or an explicit root encounters a symbolic link at .cue, including a dangling link, project commands MUST fail with nonzero exit and error.code INVALID_PROJECT. Preserve the link, linked production and enclosing production. An explicit root pointing to a valid production through a symlink to its root MUST still work.

### CUE-028
A marker containing an impossible intake sequence (brief without story, scene without a complete brief or take without scene), an invalid take digest or inconsistent listening evidence (wrong take, blank text or range outside the take) MUST fail with nonzero exit and error.code INVALID_PROJECT on next and writes. Preserve the marker and never fall through to another project.

### CUE-029
For 16-bit PCM, a byte rate inconsistent with sample rate and frame width, or a data chunk before the format chunk, MUST fail probe and import take with nonzero exit, error.code INVALID_AUDIO and no frames. Preserve next and allow a corrected import.

### CUE-030
A directory supplied as a recording MUST fail probe and import take with nonzero exit and error.code AUDIO_UNREADABLE, with a hint to choose a file. Preserve next.

### CUE-031
Repeated JSON keys within a scene, voice or cue object, including equivalent escaped names, or incorrectly cased keys MUST return nonzero with error.code INVALID_SCENE. Preserve next and allow a corrected scene with repeated fields across separate cues.

### CUE-032
Repeating a flag within a brief command MUST fail with nonzero exit and error.code INVALID_BRIEF, preserving the previous answers, revision and next. Updating a saved answer in a later command remains valid.

### CUE-033
When the destination is a symlink or a hard link to the input, import take MUST fail with nonzero exit and error.code MEDIA_CONFLICT, leaving next, the link and input unchanged. After clearing the collision, retry MUST succeed with a take playable after moving the external recording.

### CUE-034
If a stored take is replaced by a symlink, even to identical audio, review MUST fail with nonzero exit and error.code DAMAGED_TAKE without writing an excerpt or changing next. Restoring the original stored file MUST restore playback.

### CUE-035
`cue issue N --revision REV --expect TEXT --compare TEXT` MUST cite the one-based Nth entry of current show notes. Return exit 0, project, unchanged revision and issue containing id, scene_id, expectation, comparison and observation (the exact raw note with digest, revision and source range). `cue show issue` recovers this after more notes and nested restart. next MUST include issue_id and point to cue show issue preserving coverage. Retire from both on brief change.

### CUE-036
Issue creation MUST fail nonzero with error.code STALE_PROJECT on stale revision, INVALID_NOTE for an absent or invalid report number, INVALID_ISSUE for blank expectation or comparison, and ISSUE_EXISTS for a second issue on the revision. Preserve next, notes and any issue. With no current issue show issue MUST fail with NO_ISSUE. Help and next after completed raw listening MUST explain creating an issue from a numbered report and considering local editing, a retake and acceptance without buying audio.

### CUE-037
The director tried scene --help and repair --help. Both commands MUST return exit 0 and embedded guidance like cue help, even outside projects and after scripting, without changing state. Explain that the saved script is fixed, how to note a discrepancy and how to request shorter frame ranges when a WAV exceeds the listening transport.

### CUE-038
`cue run FILE [--room WAV] --out DIR` (FILE - for stdin) MUST preview without project writes. Return exit 0, project, revision, issue_id, take_sha256, supplied room_sha256 and ordered options with label, frames, path, WAV sha256 and clips. Starlark for loops over integer lists can call option(label, clip, ...) with string or integer labels (reported as strings). Each option independently joins raw take(start,end) or supplied room(start,end) clips in order in a new directory.

### CUE-039
Each WAV MUST be stereo PCM16 at 48000 Hz with hard joins. Preserve 48 kHz samples, duplicate mono across channels, interpolate 24 kHz halfway toward the next sample within the clip (truncate toward zero, hold final sample). Report each clip's source (take or room), start and end in original frames and out_start and out_end in output frames, all half-open.

### CUE-040
With no issue return NO_ISSUE. Invalid script, load, ambient file access, empty or past-end clip, missing room binding, duplicate label or exceeding limits (8192 script bytes, six options, 16 clips each, 60 output seconds each) MUST return INVALID_RECIPE. Existing output directory returns OUTPUT_EXISTS. All failures MUST be nonzero with error.code, leaving no output or project change even on a late bad clip. Help MUST explain preview, loops, room and source frames.

### CUE-041
`cue run --propose FILE [--room WAV]` MUST save the same options as preview without requiring an output directory. Return project, unchanged revision, issue_id, take_sha256, script_sha256, supplied room_sha256 and ordered options including unique id, label, frames, WAV sha256 and clips. Nested next MUST give proposal_ids and point to show issue, which includes those options under options. Invalid recipes MUST return INVALID_RECIPE without saving any options or changing next.

### CUE-042
`cue review ID [START END] --out PATH` MUST replay a frozen WAV or exact half-open stereo excerpt (48 kHz, up to ten seconds for ranges) after removing external inputs and after brief changes. Return id, full sha256, start_frame, end_frame and stage audition. Preserve next and raw notes. Use INVALID_RANGE, OUTPUT_EXISTS, UNKNOWN_OPTION and DAMAGED_OPTION respectively for bad bounds, occupied output, absent ID and altered frozen audio. Leave destinations untouched on errors.

### CUE-043
`cue show ID` MUST return option (including clips), issue with cited observation, base_revision, project, take_sha256, script_sha256 and supplied room_sha256 even after a brief change clears proposal_ids from next. Help MUST explain how to propose, recover and hear an ID. Return approval pending on show ID even after playback.

### CUE-044
`cue apply ID --reason TEXT` MUST activate a current proposal at a new revision. Return project, revision, id, sha256, actor agent, reason, verification pending and approval pending. Nested next MUST include active_id, reason and point to cue review edit. show ID includes receipt. Retrying the ID returns that receipt unchanged even after undo. A competing or brief-stale choice returns STALE_PROJECT, unknown ID UNKNOWN_OPTION, blank rationale INVALID_REASON. Failures preserve next.

### CUE-045
next MUST report policy delegated by default. `cue policy MODE --preference TEXT` sets delegated, consultative or autonomous without changing revision. Reject other modes or blank preference with INVALID_POLICY. In consultative mode apply MUST return PRODUCER_REQUIRED even after favorable notes unless explicitly followed by --producer-choice TEXT (nonblank). Record such a report as actor producer-reported with producer_choice and pending approval. Recheck policy after proposing. Autonomous permits local edits.

### CUE-046
Before activation Cue MUST match the frozen WAV and a fresh render from stored take and room to the proposed digest. Corrupt take, room or audition blocks activation with DAMAGED_TAKE, DAMAGED_ROOM or DAMAGED_OPTION, preserving next. `cue review edit [START END] --out PATH` MUST freshly render the exact choice using audition bounds, identity and fields with stage edit. Preserve raw review, raw bytes and pending verification.

### CUE-047
`cue undo ID --revision REV --reason TEXT` MUST restore raw at a new revision, remove active_id from next and leave historical ID playback available. A wrong active ID or revision returns STALE_PROJECT without changes. With no active correction review edit returns NO_EDIT. Help MUST explain policy, application and undo.

### CUE-048
review edit MUST include verify_args for `cue verify ID --revision REV --heard START END --result RESULT --note TEXT` with current ID, revision and returned range. Accept pass or fail. Return unchanged project and revision and check containing id, revision, sha256, start_frame, end_frame, result and text on the 48 kHz output. Nested next MUST report verification pass or fail, approval pending and point to show ID, whose checks preserve both outcomes in order.

### CUE-049
verify MUST reject wrong active ID or revision as STALE_PROJECT, empty or out-of-bounds output range as INVALID_RANGE, blank note or unknown result as INVALID_VERIFICATION. Preserve next and checks on failure and raw coverage on success. Brief changes reset verification to pending, keeping history. Help distinguishes listening before verification from approval. With active edit, next MUST give edit guidance and next_args ["show",ID] after pass or fail, ["review","edit","--out","PATH"] while pending.

### CUE-050
`cue run --apply FILE [--room WAV] --revision REV --key KEY --reason TEXT` MUST directly install one option at the current issue revision, with the same receipt fields, edit playback, frozen evidence and undo as apply. Save no competing proposals. Identical retries (including stdin) MUST return the original receipt even after undo. Reusing a key with different script bytes, room bytes, revision or reason returns KEY_CONFLICT without changes.

### CUE-051
Direct application MUST reject a stale revision with STALE_PROJECT, consultative policy with PRODUCER_REQUIRED, blank reason with INVALID_REASON, and multiple options, blank key or late script error with INVALID_RECIPE. Leave project and media unchanged on these failures. Help MUST explain direct application and the retry key.

### CUE-052
After apply, show ID MUST include comparison listing just the frozen batch in order with id, label, frames and sha256 per entry. Show active true for the installed choice, false for siblings. Include the current verification for the active ID matching next alongside its immutable receipt. Another session MUST be able to replay a sibling from this list without changing the decision.

### CUE-053
After undo, next MUST expose last_undo with id, revision and reason. show ID using that ID MUST return active false and the same comparison with the original receipt and checks, preserving next. Help MUST explain recovering alternatives after selection.

## Decisions

- import-source: Retrying an import of the same bytes at the same ID returns the existing receipt without advancing the revision.
