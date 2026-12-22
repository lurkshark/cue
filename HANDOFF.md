# Start the Cue rebuild

You are the coding agent coordinating a greenfield rebuild in the Cue checkout. Build the smallest complete production loop. A director should be able to leave midway through a listen, come back in a different process, hear a repair and explain the choice. The practical test is better drama with fewer producer interventions.

## First session

1. Read [SYSTEM.md](SYSTEM.md), then [the first milestone](docs/roadmap.md#1-hear-one-scene). Skim the [design decision](docs/cue-design.md#the-decision) and [discovery rules](docs/cue-design.md#project-discovery). Save the remaining background for the decision it informs.
2. Run the read-only checks below from the repository root. Fireweed 0.3.1 with the Go recipe and Codex worker was used for setup. The repository already has its config, hooks, templates, managed AGENTS block, module and first changes. The initial executable exits 2 deliberately. No acceptance evals have been written for the queued changes.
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

## First setup branch

The first commit with Fireweed configuration is `68c25a9`. While the base still predates Fireweed, use `fireweed ci 68c25a9..HEAD` for deterministic checks. The default range starts at the original README and license commit, where Fireweed cannot read fireweed.yaml and reports C01. Once the setup is on the base, use plain `fireweed ci`. If the repository was rebased, use the corresponding first configured commit as the lower bound.

On the initial local branch, manual start can warn P04 because the pending change is absent on main. It still assigns IDs and enters evals. Running start or done in this checkout advances real work. Use a disposable clone for rehearsal.

## Start one change

A local setup commit and a clean worktree allow `fireweed doctor --no-agent`. This runs setup and scratch canaries. It does not test access to a coding model. The initial queue is [resume-intake](changes/0001-resume-intake.md), [import-source](changes/0002-import-source.md) and [probe-wave](changes/0003-probe-wave.md). Fireweed moves completed files into the archive. Use `fireweed list` for live paths.

The manual controller path launches no worker processes for development. For a clean checkout with the first change still queued, use the following.

```sh
fireweed start resume-intake
fireweed context resume-intake
```

Read the returned playbook and assigned IDs. During evals, write failing black-box tests in `packages/cue/evals/`. Keep behavior out of the facade. Check for a meaningful failed assertion per new ID, rather than a compiler failure. Run `fireweed verify`. The controller runs `fireweed done` only after satisfying that phase. It verifies again and commits. Refresh `fireweed status` and `fireweed context CHANGE` for each next phase. Respect the audit and any requested revisions. During implementation change disposable code only. Keep evals frozen. Run the full verification before advancing. Never call done from inside an automated worker.

For a separately authorized automated run use `fireweed next` from an approved base. It launches configured coding agents and commits work. An unmerged setup branch may report waiting for base approval. If the owner explicitly wants to run that local queue before merge, `fireweed next --allow-unmerged` operates on one change. Choose one controller path per worktree. No automatic runner is needed to read or validate this handoff.

After each completed change run `fireweed check`, `fireweed coverage cue`, `go test ./...` and the relevant user-level check in [acceptance](docs/acceptance.md). Use the CI range above for history, hooks and canaries. Run `fireweed playbook author-change` before extending the queue. Use `fireweed new-change cue SLUG`, one externally observable result per change, local new handles, and `fireweed stamp SLUG` for modifications or removals. Verify the projected spec. Keep new dependencies and changes to protected setup in appropriate owner work outside worker phases.

## What to report back

Give the change, the failing evidence and the verified behavior, one example an agent can run, remaining blind spots and the next smallest useful change. State which audio was actually heard. Do not infer attention from coverage or call counts. No earlier approval, key or spending limit transfers to this project.

## Optional historical material

The separate local companion is named `cue-reference.zip`. Its [map](docs/field-guide.md) points to the original trials, tests and implementation. Keep it outside this repository. It is unnecessary for the first queue. Use past results to choose good experiments. Write new behavior from the projected spec and public interface. The embedded help in the finished product must support directors who have never seen this handoff.

## Suggested starting prompt

> Coordinate the Cue rebuild in this checkout. Read AGENTS.md, SYSTEM.md and HANDOFF.md. Inspect Fireweed status and the projected module. Start with the first eligible change, use the phase playbooks and gather fail-first evidence through cue.Run. Keep the first milestone offline. Work toward a director who can resume and hear one imported scene. Keep the prototype outside the build and ask for no provider credentials. Report what was verified, what remains open and the next smallest useful change.
