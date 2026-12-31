# Cue

Cue is a command-line tool that lets an agent produce radio drama: multi-speaker dialogue, sound effects, ambience and music. The agent imports a story, casts voices, orders authorized recordings, listens, fixes, mixes and delivers. The [design](cue-design.md) describes the experience and [SYSTEM.md](SYSTEM.md) is the product contract.

> **The interface is being rebuilt.** This page describes the new one: 17 commands, with the work itself done in scripts. The approved [changes](changes/) build it step by step. Until the last one is finished, a release or a build of `main` can still have the old commands. `cue help` lists the ones your version has.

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
bin/cue help
bin/cue init my-play
bin/cue --project my-play next
```

Every command prints one JSON object. `next` reports the most useful next step and why it matters, with a script or a command that takes it. `cue help` teaches the workflow and explains every script operation, and it works without a project.

## Working with scripts

A production is written and edited in Starlark, a small language that reads like Python. This script adds a story and drafts a scene.

```python
story = project.add_source("story", files["story"].text)
project.brief.update(title="The Sunday Post", audience="Adults")
project.set_strategy("integrated-scene@2")
iris = project.add_voice("iris", name="Iris", direction="Warm, dry Yorkshire delivery.")
scene = project.add_scene("01", title="Sorting Office", source=story)
scene.say(iris, "Dad had a particular way of ringing the bell.", id="iris-01")
report(project.impact().summary())
```

Run it to see what it would do, then apply the change that it saved.

```sh
cd my-play
cue run --file story=../story.txt opening.star
cue apply change_1 --reason "Draft the opening"
cue eval '[s.id for s in project.scenes]'
```

- `cue run` previews. It returns reports, audio to hear and a saved change, and leaves the project as it was.
- `cue apply` commits exactly what was previewed. If something the script used has changed since, it refuses and says what.
- `cue eval` returns the value of one expression and can't change anything.
- A script reads only the files named with `--file`.

A script can prepare an order. It can't spend money, permit the use of a voice or record a producer's decision. `cue grant`, `cue apply --permit-generation` and `cue attest` do that. `cue help policy` explains who decides what.

`cue listen` plays or fetches audio, `cue check` and `cue render` measure and produce the finished program, and `cue export` writes a copy. An agent that accepts audio can use `cue mcp` and hear a preview with its result.

To point an agent at Cue, add a line such as the following to its instructions: "Read `cue help`, start each session with `cue next`, and use `cue run` and `cue eval` for all work on the production."

## Spending

Only `cue submit` places a paid order. It needs a key (`OPENROUTER_API_KEY` or `FAL_KEY`), a project budget, and a grant for that exact order.

```sh
cue budget 5000000
cue grant order_19 --reserve 60000 --reason "The producer approved the auditions."
cue submit order_19
cue sync
```

Amounts are in millionths of a US dollar, so the budget here is $5. Running `submit` again continues an interrupted order and never sends the same recording request twice. `cue sync` collects results, charges and prices from the providers without ordering anything.

The agent running Cue can set the budget and issue the grant itself, and Cue can't check that a producer agreed. **Set a spending cap on the provider account before you give an agent a key.** Cue's budget guards against accidents. The provider's cap is the limit that holds.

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

> Work in `/workspace/cue` and read `AGENTS.md`. Cue is a CLI with no background service. Export `PATH="$HOME/.local/bin:$PATH"` and `CGO_ENABLED=0`, and unset `OPENROUTER_API_KEY` and `FAL_KEY`. Check `fireweed version` and `fireweed worker-mode` before claiming work. Expect delegated workers and trusted audits. Run `go build -mod=readonly -o bin/cue .`, `bin/cue help` and `go test ./packages/audio/...` to verify the build and audio processing. Keep checks offline.

## Change behavior

Cue is built with [Fireweed](https://github.com/lurkshark/fireweed). The requirements are in the `SPEC.md` of each folder in [packages](packages/), and each change to them is a file in [changes](changes/). Finished changes move to `changes/archive`.

1. Read the output of `fireweed playbook author-change`, then create a file with `fireweed new-change MODULE SLUG`.
2. Run `fireweed stamp SLUG` if the change modifies or removes a requirement, then run `fireweed check`.
3. Review the change file and merge it to `main`. Merging approves it.
4. On a branch from the updated `main`, run `fireweed worker-mode` and follow the workflow below. Run one controller at a time. Fireweed commits each phase.
5. If work stops, check `fireweed status` and `fireweed context SLUG`, fix the cause and resume. Don't weaken an eval, skip a change or silence an audit finding to get past it.

Locally, leave `FIREWEED_WORKER_MODE` unset. Run `fireweed next` to take one approved change through evals, audit and implementation with the commands in [fireweed.yaml](fireweed.yaml).

In Codex Cloud, set `FIREWEED_WORKER_MODE=delegate` in the environment. Follow `fireweed help delegate` to dispatch each phase to a fresh subagent. The trusted auditor must follow the audit playbook's reading restrictions because the host does not enforce them through tool isolation.

Setup files such as this one, `SYSTEM.md`, `fireweed.yaml` and the hooks are protected from workers. Commit changes to them directly.
