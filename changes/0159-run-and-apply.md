---
module: cue
set:
    depends_on:
        - audio
        - providers
        - script
        - store
---

## Motivation

Today a script is previewed, then run again to apply it. The second run can fail or do something else, so scripts carry retry keys, approval tokens and three modes to guard the gap. Issue #72 is one result: an edit that previews well can't be applied. The design makes what was previewed the thing that is committed.

## Interface

- `cue eval EXPR` returns the value of one expression.
- `cue run FILE`, `cue run -` and `cue run -e CODE` preview a script.
- `cue apply CHANGE --reason TEXT` commits a saved change.

`cue run` returns `project`, `revision`, `reports`, `audio` and `changes`. Each change has `id`, `label`, `impact`, `needs`, `previews` and `expires_at`. Scripts get `report(value)`, `project.title`, `project.revision`, `project.base`, `project.brief.update(title=...)`, `project.candidate(label)`, `project.changes`, `project.change(id)` and `project.impact()`, which describes the edits staged so far.

A failure prints `{"error": {"code", "message", "hint", ...}}` and exits nonzero. `STALE_CHANGE` adds `changed`, a list of references.

## Added

### new:was-cue-070
`cue eval EXPR` MUST return one expression's value as JSON, together with `project` and `revision`. It MUST refuse anything that would stage an edit, report or play audio.

### new:was-cue-071
`cue run` MUST accept a file, standard input or `-e CODE` with the same result. It returns `report` values in call order. A failure returns the line and the operation, and saves no change.

### new:was-cue-073
A script MUST have no access to files, processes, the environment, credentials, the network or the database, except what the command line names. An attempt fails with an error that says so. Text in a project is never run as code.

### new:was-cue-074
Scripts MUST have finite limits on source size, arguments, steps, result size, time and memory. Passing one returns `LIMIT_EXCEEDED` with the name of the limit and saves no change. `CUE_HOST_LIMITS` can lower each limit. `cue help limits` lists the current values.

### new:was-cue-076
Reads in a script MUST see the edits it has already staged, while `project.base` stays as the run found it. Looping over a collection visits the members it had when the loop started.

### new:was-cue-077
`cue apply CHANGE --reason TEXT` MUST commit exactly what the run previewed, in one transaction, and return a receipt with the actor, the reason and both revisions. It doesn't run the script again, so changing or deleting the script file after the run has no effect.

### new:was-cue-078
Applying a change again MUST return its first receipt and commit nothing, even after later work, with another reason or from two processes at once.

### new:was-cue-095
`project.candidate(label)` MUST save the working copy at that point as its own change. Edits made later in the script don't alter it. If the working copy at the end differs from the project and from every candidate, it is saved whole as one more change without a label.

### new:was-cue-096
A run that stages edits MUST save them as a change with an `id`, and leave the project's content and revision as they were. If the staged edits leave the project the same as before, `changes` is empty.

### new:was-cue-098
If anything the script read or changed has since changed, `cue apply` MUST fail with `STALE_CHANGE`, list it in `changed` and commit nothing. Reading a collection covers its membership and order. Other commits MUST NOT block the change. Heard reports, notes, spending and a new project revision never block it, even if the script read them.

### new:was-cue-099
Applying one change MUST retire the others from the same run. Applying a retired, expired or unknown change fails with `CHANGE_RETIRED`, `CHANGE_EXPIRED` or `CHANGE_NOT_FOUND`, and a blank reason with `REASON_REQUIRED`. A change from another project counts as unknown.

### new:was-cue-268
A script MUST have 15 seconds to finish by default. Time that Cue spends waiting for the catalog doesn't count.

### new:change-lifetime
A change MUST stay usable for seven days, across restarts. `project.change(id)` returns its label, impact, needs, state and receipt, also after it was applied, retired or has expired.

### new:refused-early
`cue run` MUST fail if the project as it is now can't accept the staged edits, with the same `error.code` and `error.subject` that applying them would give. A change that `cue run` saved can then be applied unless something changes or it lists `needs`.

### new:find-changes
`project.changes` MUST list the project's saved changes, oldest first, with their label, state, needs and expiry, also in a new process.

## Modified

## Removed

## Decisions

- @spec(new:was-cue-098) Cue records reads at the level of a project object, such as a scene or a voice, and of collection membership.

- @spec(new:was-cue-095) A run returns its changes in the order in which the script created them, with the unlabeled one last.

- An edit that leaves the project's content the same keeps the current content revision.

- Script source is capped at 1 MiB. A script has a budget of four million steps and is canceled after 15 seconds.

## Notes

`needs` lists what the agent has to obtain outside the script before applying, such as the producer's choice or permission to send a recording. It stays empty until later changes add those rules.
