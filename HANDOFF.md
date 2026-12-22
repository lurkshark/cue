# Start the Cue rebuild

You are the coding agent coordinating a greenfield rebuild in the Cue checkout. Build the smallest complete production loop. A director should be able to leave midway through a listen, come back in a different process, hear a repair and explain the choice. The practical test is better drama with fewer producer interventions.

## First session

1. Read [SYSTEM.md](SYSTEM.md), then [the first milestone](docs/roadmap.md#1-hear-one-scene). Skim the [design decision](docs/cue-design.md#the-decision) and [discovery rules](docs/cue-design.md#project-discovery). Save the remaining background for the decision it informs.
2. Run the read-only checks below from the repository root. Fireweed 0.3.1 with the Go recipe and Codex worker was used for setup. The repository already has its config, hooks, templates, managed AGENTS block, module and first changes. The [applied spec](packages/cue/SPEC.md) and [archive](changes/archive) record the first offline listening path.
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

The [signal exercise](README.md#try-the-signal-exercise) works through review. In a guided run, the full raw excerpt matched all 153,601 source frames. The listener heard three closely spaced strikes. After a report covering [0, 72000), a new process in a nested folder offered [72000, 153601). Fetching the tail left coverage unchanged. A second report completed coverage at the original content revision. The first observation remained available via `cue show notes`.

The [fresh director exercise](docs/acceptance.md#fresh-director-protocol) with an actual spoken take remains open. Use a permitted external recording. Give the director built-in help and listening access without the guided command sequence. Record any intervention before planning the next change.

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

> Coordinate the Cue rebuild in this checkout. Read AGENTS.md, SYSTEM.md and HANDOFF.md. Inspect Fireweed status and the projected module. Start with the first eligible change, use the phase playbooks and gather fail-first evidence through cue.Run. Keep the first milestone offline. Work toward a director who can resume and hear one imported scene. Keep the prototype outside the build and ask for no provider credentials. Report what was verified, what remains open and the next smallest useful change.
