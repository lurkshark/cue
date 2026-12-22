# Start the Cue rebuild

You are the coding agent coordinating a greenfield rebuild in the Cue checkout. Build the smallest complete production loop. A director should be able to leave midway through a listen, come back in a different process, hear a repair and explain the choice. The practical test is better drama with fewer producer interventions.

## First session

1. Read [SYSTEM.md](SYSTEM.md), then [the second milestone](docs/roadmap.md#2-preserve-the-performance). Skim the [design decision](docs/cue-design.md#the-decision) and [discovery rules](docs/cue-design.md#project-discovery). Save the remaining background for the decision it informs.
2. Run the read-only checks below from the repository root. Fireweed 0.3.1 with the Go recipe and Codex worker was used for setup. The repository already has its config, hooks, templates, managed AGENTS block, module and first changes. The [applied spec](packages/cue/SPEC.md) and [archive](changes/archive) record the applied offline listening and correction path.
3. If status shows a held change, resume its context. Otherwise take the first eligible queued change. Read its projected behavior. Work one change at a time. Stop at the scope of the assignment if asked only to plan or write evals.

```sh
git status --short --branch
fireweed version
fireweed check
fireweed status
fireweed list
fireweed show cue --projected
go test ./...
```

## Listening checkpoint

PR #2 provided the original 34 specs. The [listening report](docs/listening-trial.md) records the subsequent blind Weather intake, a second director's exact choice, the ferry control and the limitations of each trial. The [runnable example](README.md#try-the-signal-exercise) now reaches a verified reversible correction. The active spec includes CUE-053. Check the live projection for later changes.

Begin with `cue next` inside any production subfolder. Before selection, `cue show issue` recovers the cited observation and options. After selection, inspect `cue show ID` using `active_id`. Follow the comparison to replay another ID. `review edit` renders from the saved sources. Use its `verify_args` only after listening. Read the top-level verification and checked output range in next. Receipt status is historical. Raw coverage is revision-specific and uses the source clock. No listening report grants approval.

The next small production experiment is a level comparison on the isolated knock. Compare unchanged and gently attenuated versions in context before committing to a gain control. Preserve all surrounding speech. Also test a cut with nonmatching ambience before designing fades. The script still cannot be revised in place. Keep the page-turn discrepancy visible in the notes. The design's full host, persistence, mixing and provider sections remain proposals.

Editing currently uses Go Starlark and its indirect x/sys dependency. An offline builder needs these pinned modules already cached. Run `GOPROXY=off go test ./...` to confirm. The resulting executable is self-contained. Include THIRD_PARTY_LICENSES.txt with distributions.

## Local checks

The configured base includes the Fireweed setup. Run plain `fireweed ci` for deterministic checks. Manual start can warn P04 for a new pending change absent on main. It still assigns IDs and enters evals. Running start or done in this checkout advances real work. Use a disposable clone for rehearsal.

## Start one change

A local setup commit and a clean worktree allow `fireweed doctor --no-agent`. This runs setup and scratch canaries. It does not test access to a coding model. Fireweed moves completed files into the archive. Use `fireweed list` for live paths.

The manual controller path launches no worker processes for development. In a clean checkout replace SLUG with the first eligible queued change. If the queue is empty, use the authoring instructions below.

```sh
fireweed start SLUG
fireweed context SLUG
```

Read the returned playbook and assigned IDs. During evals, write failing black-box tests in `packages/cue/evals/`. Keep behavior out of the facade. Check for a meaningful failed assertion per new ID, rather than a compiler failure. Run `fireweed verify`. The controller runs `fireweed done` only after satisfying that phase. It verifies again and commits. Refresh `fireweed status` and `fireweed context CHANGE` for each next phase. Respect the audit and any requested revisions. During implementation change disposable code only. Keep evals frozen. Run the full verification before advancing. Never call done from inside an automated worker.

For a separately authorized automated run use `fireweed next` from an approved base. It launches configured coding agents and commits work. An unmerged setup branch may report waiting for base approval. If the owner explicitly wants to run that local queue before merge, `fireweed next --allow-unmerged` operates on one change. Choose one controller path per worktree. No automatic runner is needed to read or validate this handoff.

After each completed change run `fireweed check`, `fireweed coverage cue`, `go test ./...` and the relevant user-level check in [acceptance](docs/acceptance.md). Use the CI command above for history, hooks and canaries. Run `fireweed playbook author-change` before extending the queue. Use `fireweed new-change cue SLUG`, one externally observable result per change, local new handles, and `fireweed stamp SLUG` for modifications or removals. Verify the projected spec. Keep new dependencies and changes to protected setup in appropriate owner work outside worker phases.

## What to report back

Give the change, the failing evidence and the verified behavior, one example an agent can run, remaining blind spots and the next smallest useful change. State which audio was actually heard. Do not infer attention from coverage or call counts. No earlier approval, key or spending limit transfers to this project.

## Optional historical material

The separate local companion is named `cue-reference.zip`. Its [map](docs/field-guide.md) points to the original trials, tests and implementation. Keep it outside this repository. It is unnecessary for the first queue. Use past results to choose good experiments. Write new behavior from the projected spec and public interface. The embedded help in the finished product must support directors who have never seen this handoff.

## Suggested starting prompt

> Coordinate the Cue rebuild in this checkout. Read AGENTS.md, SYSTEM.md and HANDOFF.md. Inspect Fireweed status and the projected module. Start with the first eligible change, use the phase playbooks and gather fail-first evidence through cue.Run. Keep development offline. Start from the verified correction path and use a fresh listening trial to choose the next small improvement. Keep the prototype outside the build and ask for no provider credentials. Report what was verified, what remains open and the next smallest useful change.
