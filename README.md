# Cue

Cue is a command-line tool that lets an agent produce radio drama: multi-speaker dialogue, sound effects, ambience and music. The agent imports a story, casts voices, orders authorized recordings, listens, fixes, mixes and delivers. The [design](cue-design.md) describes the experience and [SYSTEM.md](SYSTEM.md) is the product contract.

## Install with Homebrew

Install Cue on macOS or Linux (Intel or ARM64) with the full formula name.

```sh
brew install lurkshark/tap/cue
cue help
```

Homebrew's `brew install cue` installs the CUE configuration language. Both packages provide a `cue` executable and share a Homebrew installation path. If you already use that tool, extract the matching [Cue release archive](https://github.com/lurkshark/cue/releases) into a separate directory and run it by path.

See [Releasing Cue](docs/RELEASING.md) for local packaging, GitHub Actions setup and tap updates.

## Build and try it

Cue needs Go 1.26. It has no Python or FFmpeg dependency.

```sh
export CGO_ENABLED=0
go build -o bin/cue .
bin/cue help workflows
bin/cue init my-play
bin/cue --project my-play next
```

Every command prints one JSON object. `next` reports the most useful next step, and `next_args` gives the arguments for a follow-up command. `cue help TOPIC` and `cue COMMAND --help` work without a project.

## Automating a production

Cue has a built-in scripting language, Starlark, that reads like Python. Try it before you write a program around the commands. One script can query every scene, take and approval, compare edits and audition the results together.

```sh
bin/cue api
bin/cue api examples
bin/cue --project my-play eval '[s.id for s in project.scenes]'
echo 'report(project.scenes, fields=["id", "title"])' | bin/cue --project my-play run -
```

`eval` only reads. `run` shows a preview by default, and `--apply` with a key and a reason commits the edits. A script cannot place an order, grant spending or permission, or approve work. `cue help run` lists the options, and `cue run @builtin/review-joins --arg scene=01` is a ready-made script that plays the joins in an edited scene.

To point an agent at this, add a line such as the following to its instructions: "Before writing a script around Cue, read `cue api` and `cue api examples`, and use `cue eval` or `cue run` when they cover the task."

## Spending

Only `cue submit` places a paid order. It needs `OPENROUTER_API_KEY` or `FAL_KEY`, a project budget, a quote and a grant. `cue prices`, `cue poll` and `cue sync-cost` also contact a provider, without ordering anything.

The agent running Cue can set the budget and issue the grant itself, and Cue cannot check that a producer agreed. **Set a spending cap on the provider account before you give an agent a key.** Cue's budget guards against accidents. The provider's cap is the limit that holds.

## Verify a checkout

Use a full clone, because Fireweed checks the commits since the branch left `main`.

```sh
go install github.com/lurkshark/fireweed@v0.3.2
export CGO_ENABLED=0
unset OPENROUTER_API_KEY FAL_KEY
go vet ./...
fireweed ci
```

All tests run offline with synthetic audio and simulated providers. CI runs the same checks.

## Codex Cloud

Use `lurkshark/cue` on `main` with full history at `/workspace/cue`. Set the **Install script** to `sh /workspace/cue/scripts/setup-cloud.sh` and the runtime variable `FIREWEED_WORKER_MODE` to `delegate`. The installer prepares Go, Fireweed, the dependency cache and the Cue binary on Linux amd64.

Use the following **Start skill** for each task.

> Work in `/workspace/cue` and read `AGENTS.md`. Cue is a CLI with no background service. Export `PATH="$HOME/.local/bin:$PATH"` and `CGO_ENABLED=0`, and unset `OPENROUTER_API_KEY` and `FAL_KEY`. Check `fireweed version` and `fireweed worker-mode` before claiming work. Expect delegated workers and trusted audits. Run `go build -mod=readonly -o bin/cue .` and `bin/cue probe testdata/radio/relay.mp3` to verify stereo audio at 48 kHz. Keep checks offline.

## Change behavior

Cue is built with [Fireweed](https://github.com/lurkshark/fireweed). The requirements are in [packages/cue/SPEC.md](packages/cue/SPEC.md), and each change to them is a file in [changes](changes/). Finished changes move to `changes/archive`.

1. Read the output of `fireweed playbook author-change`, then create a file with `fireweed new-change cue SLUG`.
2. Run `fireweed stamp SLUG` if the change modifies or removes a requirement, then run `fireweed check`.
3. Review the change file and merge it to `main`. Merging approves it.
4. On a branch from the updated `main`, run `fireweed worker-mode` and follow the workflow below. Run one controller at a time. Fireweed commits each phase.
5. If work stops, check `fireweed status` and `fireweed context SLUG`, fix the cause and resume. Don't weaken an eval, skip a change or silence an audit finding to get past it.

Locally, leave `FIREWEED_WORKER_MODE` unset. Run `fireweed next` to take one approved change through evals, audit and implementation with the commands in [fireweed.yaml](fireweed.yaml).

In Codex Cloud, set `FIREWEED_WORKER_MODE=delegate` in the environment. Follow `fireweed help delegate` to dispatch each phase to a fresh subagent. The trusted auditor must follow the audit playbook's reading restrictions because the host does not enforce them through tool isolation.

Setup files such as this one, `SYSTEM.md`, `fireweed.yaml` and the hooks are protected from workers. Commit changes to them directly.
