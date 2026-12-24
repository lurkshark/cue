# Cue

Cue helps an agent turn a story into a radio drama. The [design](cue-design.md) describes the experience. The [Fireweed queue](changes/) defines the rebuild in 86 ordered changes with 212 testable requirements. This branch starts with a Go command boundary, a disposable stub and [original audio fixtures](testdata/radio/README.md). The initial binary deliberately exits with status 2.

## Goal for the coding agent

> Complete the Cue rebuild from the entire authored Fireweed queue in this checkout. Follow the controller instructions below. Work through every change in order, including fail-first evals, audit and implementation. Recover from interruptions and keep going across milestones. Use only offline audio and simulated provider requests. Finish when scripts/check-parity.sh passes and report the two delivery journeys, verification evidence and any remaining limitations.

## Verifying the completed rebuild

Use a full clone with the `origin/dev/cue-rebuild-base` remote-tracking branch. From the repository root, run both checks with Go 1.26 and Fireweed 0.3.1.

```sh
export CGO_ENABLED=0
unset OPENROUTER_API_KEY FAL_KEY
fireweed ci
scripts/check-parity.sh
```

Keep `dev/cue-rebuild-base` at `66e91c1`. It joins the authored setup (`740eeaa`) and its squash on main (`d09060c`). All three have the same tree and the original 86 pending changes. This gives Fireweed one range containing every rebuild phase and subsequent merge. Starting from either setup alone would also include the other setup's initial commit, whose parent predates `fireweed.yaml`. Parity checks the exact baseline commit before comparing the original requirements with the active spec.

## Original controller instructions

Use Go 1.26, Fireweed 0.3.1 and a configured Codex CLI for automatic phases. Work from a clean checkout of `dev/upfront-changes`. Preserve that branch as the baseline. On the first run only, create an execution branch from it.

```sh
git switch -c dev/cue-parity-run dev/upfront-changes
export CGO_ENABLED=0
unset OPENROUTER_API_KEY FAL_KEY
fireweed doctor --no-agent
fireweed check
fireweed status
```

1. Read [SYSTEM.md](SYSTEM.md). Check `fireweed list` and `fireweed status`. The first eligible change is [production-root](changes/0001-production-root.md). The initial empty module spec grows as changes land. Use the active change for precise command syntax and acceptance criteria. The design also contains exploratory examples.
2. Run `fireweed next` repeatedly. It starts or resumes one change, invokes configured Codex workers, verifies the phases and records the commits. Use `fireweed run --max 3` for bounded batches once the loop is reliable. These commands use real coding agents. Keep a single controller. Do not run them from a worker. Automatic workers require a host that allows Codex to start and write the checkout.
3. After a stop or context reset, return to the same execution branch and worktree. Inspect Git status, Fireweed status, and `fireweed context SLUG` for held work. Preserve partial work. Follow the diagnostic and retry the same change. A blocked queue or a successful no-op is not completion. Do not skip changes, rewrite the baseline, copy code from other branches, weaken evals or silence a real audit finding.
4. For manual execution use `fireweed start SLUG` only for a new eligible change. For each phase read its context and playbook, perform that step, run `fireweed verify` then `fireweed done`. Fireweed owns the phase commits. Keep the audit separate from implementation. If a genuine specification conflict prevents progress, report the exact change, diagnostic and smallest necessary correction.
5. At each milestone run `fireweed ci` and exercise the new behavior through the binary. After the queue drains, run [scripts/check-parity.sh](scripts/check-parity.sh) from the repository root. It checks each original archive and requirement, coverage, history, clean tests, native and Linux builds and a CLI smoke test. Include the [end-to-end evals](changes/0086-delivery-audit.md) in the final report. After application, find each change under `changes/archive/`.

## Milestones

| Changes | What the director can demonstrate |
| --- | --- |
| 0001–0007 | Discover a nested project, resume intake, edit the bible, write scenes with a narrator or cast and retire or restore scenes. |
| 0008–0020 | Ingest recordings, manage voice permissions, hear a bounded page, compare speakers and check words, tones and timing. |
| 0021–0027 | Explain stale decisions, choose a remedy under policy, keep and compare alternate takes. |
| 0028–0041 | Combine Starlark selections, fix Point Orra’s descending signal, audition alternatives and commit the exact choice after restart. |
| 0042–0057 | Reuse sounds across rooms, time and duck layers, render stems, revise a stereo program and register a delivery. |
| 0058–0064 | Reuse pinned recipes and treatments, carry pending choices into independent revisions and reproduce cold audio with a warm cache. |
| 0065–0073 | Direct integrated Seed and layered Drama productions, compare request fingerprints, forecast a script, audition voices and terms. |
| 0074–0083 | Exercise OpenRouter and queued fal delivery, local limits, cost reconciliation, recovery and deliberate retakes through fake transports. |
| 0084–0086 | Resume with embedded help alone, independently verify the master and distinguish technical success from creative approval. |

## Scope

Parity means a director can do the work demonstrated in RadioGen. The new CLI uses project discovery or `--project`, explicit media imports, `issue` and `decide` for defects, and separate quotes, grants and submissions for recordings. The single-scene line editor is covered by change 0035. No historical project migration or exact flag compatibility is required. The design, changes and synthetic inputs stand alone. No prior checkout, production assets, API keys, dollar authorization or hosted audio service is needed to verify the rebuild.
