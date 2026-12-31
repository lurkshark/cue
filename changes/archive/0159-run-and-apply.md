---
audit_rounds: 1
module: cue
phase: applied
run: 20261231T214250-8e6964b35f302c8022704946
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

## Modified

## Removed

## Decisions

- @spec(CUE-393) Cue records reads at the level of a project object, such as a scene or a voice, and of collection membership.

- @spec(CUE-391) A run returns its changes in the order in which the script created them, with the unlabeled one last.

- An edit that leaves the project's content the same keeps the current content revision.

- Script source is capped at 1 MiB. A script has a budget of four million steps and is canceled after 15 seconds.

- @spec(CUE-387) `CUE_HOST_LIMITS` is a JSON object with optional integer ceilings `program_bytes`, `argument_bytes`, `steps`, `result_bytes`, `time_ms` and `memory_bytes`. `cue help limits` returns effective ceilings under `limits`, and a failure names its ceiling in `error.limit`.

- @spec(CUE-384) The expression result is `value`. @spec(CUE-389) The `receipt` contains `actor`, `reason`, `prior_revision` and `revision`.

- @spec(CUE-393) A run reading `project.changes` depends on the saved collection's membership at the start of the run. The run's own saved changes count as part of that snapshot at apply time.

- @spec(CUE-394) Omitting `--reason` is equivalent to giving a blank reason. @spec(CUE-396) The lifecycle states are `pending`, `applied`, `retired` and `expired`.

- @spec(CUE-397) A blank or whitespace-only working title fails validation with `INVALID_TITLE` and subject `title`.

- @spec(CUE-387) Arguments and encoded results each have a default ceiling of 1 MiB. Inline code and expressions use the program ceiling. A result includes its JSON envelope and terminating newline.

- @spec(CUE-389) The receipt identifies the applying actor as `agent`. @spec(CUE-390) A repeated apply returns the original receipt with the project's current identity.

- @spec(CUE-391) A candidate that matches the base can be chosen when the run also saved an edited alternative. Applying it records a receipt and retires the alternatives at the current content revision.

- @spec(CUE-396) A pending change expires when the clock reaches `expires_at`. @spec(CUE-398) The listing uses catalog insertion order, with candidates from a run in script order.

## Notes

`needs` lists what the agent has to obtain outside the script before applying, such as the producer's choice or permission to send a recording. It stays empty until later changes add those rules.

- The public apply route cannot receive an invalid staged edit by design. The title validation eval checks the applicable domain code and subject, verifies that the run saves nothing after an invalid edit, and applies a valid edit against the same project.
- Fail-first on `f7003c9` used `CGO_ENABLED=0 go test -json ./packages/cue/evals -run '^Test_CUE_(38[4-9]|39[0-8])_' -count=1` with provider keys unset. Nineteen tests failed on observable command behavior, covering every ID from CUE-384 through CUE-398. The retry adds direct listing assertions for `eval`, `run` and `apply`. The existing help and unknown-command evals determine which of those commands are supported by invoking each against a fresh project.
- The audit correction samples the title, selected change with its receipt, and sibling state together through `cue eval` while another process applies. It also checks stale rejection for a title setter with no title read and measures the default execution deadline with a lazy range workload. All three new evals built and failed on recovered baseline `a6c2d7f` because the public `eval` and `run` commands were unavailable. The targeted run used `CGO_ENABLED=0 go test -json ./packages/cue/evals -run '^Test_CUE_(389_ApplyPublishesOneSnapshot|393_InterveningEditMakesWriteOnlyPreviewStale|395_DefaultExecutionDeadline)$' -count=1` with provider keys unset.
- Fireweed v0.3.2 rejects changes to approved `conditional_cases` metadata. The following evals skip while their required public routes are unavailable. Each ID also has reachable coverage in this change.

  | Eval | Prerequisite |
  | --- | --- |
  | `Test_CUE_384_EvalRefusesAPlayableAudioOperation` | `listen` supplies playable audio. |
  | `Test_CUE_386_NamedFileAccessDoesNotReadItsSiblings` | `script-inputs` supplies `--file`. |
  | `Test_CUE_388_SceneLoopKeepsMembershipAtIterationStart` | `write-scenes` supplies scene creation. |
  | `Test_CUE_393_OtherSceneCommitAndNewProjectRevisionDoNotBlock` | `write-scenes` supplies scene creation and editing. |
  | `Test_CUE_393_SceneOrderReadMakesReorderedPreviewStale` | `program` supplies scene ordering. |
  | `Test_CUE_393_HeardReportReadDoesNotBlockApply` | `listen` supplies playback and heard reports. |
  | `Test_CUE_393_NoteReadDoesNotBlockApply` | `policy-and-decisions` supplies note recording. |
  | `Test_CUE_393_SpendingReadDoesNotBlockApply` | `sync-charges` supplies external charge reporting. |

- The command dispatcher, host and project catalog changes can be implemented in the disposable `packages/cue/internal/command` and `packages/cue/internal/project` files without changing the declared Go facade.
- Implementation verification passed with provider keys unset and `CGO_ENABLED=0`. The focused eval run covered CUE-018, CUE-224, CUE-383 and CUE-384 through CUE-398. A separately built CLI confirmed a base candidate keeps the content revision, applying it retires its sibling, editing a title and then restoring it makes an earlier title edit stale, and an oversized result saves nothing.
## Provenance

- evals 2026-12-31T21:56:19.425096896Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=98 failing=37 passing=53
- audit 2026-12-31T21:57:13.784312228Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2026-12-31T22:02:22.621518399Z agent=manual fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=101 failing=40 passing=53
- audit 2026-12-31T22:02:47.10212854Z agent=manual fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T22:14:47.557594418Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=113 failing=0 passing=105

## Audit

No findings; checked CUE-384, CUE-385, CUE-386, CUE-387, CUE-388, CUE-389, CUE-390, CUE-391, CUE-392, CUE-393, CUE-394, CUE-395, CUE-396, CUE-397, CUE-398
## Recovery

- Recovered evals from attempt 1 (82bf84fc2f2f5f22a79b0d76e09ea4bf134b3401).
  Blocked reason: evals hosted attempt allowance exhausted
  Rationale: Cover atomic publication, write-only conflicts, and actual default timeout before re-auditing CUE-389, CUE-393 and CUE-395.

