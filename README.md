# Cue

Cue is a command-line tool that lets an agent produce radio drama: multi-speaker dialogue, sound effects, ambience and music. The agent imports a story, casts voices, orders authorized recordings, listens, fixes, mixes and delivers. The [design](cue-design.md) describes the experience and [SYSTEM.md](SYSTEM.md) is the product contract.

Cue has 17 commands plus `--version`. Write and inspect the production in Starlark. Use commands to apply changes, grant spending authority, fetch audio and deliver the result. Run `cue help` to see which commands your installed version offers. Projects from an earlier format need the release that created them.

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

Commands print one JSON object on stdout. The `cue mcp` server speaks the Model Context Protocol over stdin and stdout. `next` reports the most useful next step and why it matters, with a script or a command that takes it. `cue help` teaches the workflow and explains every script operation, and it works without a project.

## Working with scripts

A production is written and edited in Starlark, a small language that reads like Python. Start with the empty `my-play` project created above. Save this script as `opening.star` in the directory where you built Cue, alongside `my-play`.

```python
story = project.add_source("story", files["story"].text)
project.brief.update(title="The Sunday Post", audience="Adults")
project.set_strategy("integrated-scene@2")
iris = project.add_voice("iris", name="Iris", direction="Warm, dry Yorkshire delivery.")
scene = project.add_scene("01", title="Sorting Office", source=story)
scene.say(iris, "Dad had a particular way of ringing the bell.", id="iris-01")
report(project.impact().summary())
```

Preview the scene, inspect the result, then use the ID in `changes[0].id` to apply it. This shell example uses [jq](https://jqlang.org/) to read the ID.

```sh
printf '%s\n' 'Dad had a particular way of ringing the bell.' > story.txt
bin/cue --project my-play run --file story=story.txt opening.star > preview.json
cat preview.json
change=$(jq -er '.changes[0].id' preview.json)
bin/cue --project my-play apply "$change" --reason "Draft the opening"
bin/cue --project my-play eval '[s.id for s in project.scenes]'
bin/cue --project my-play next
```

- `cue run` previews. It returns reports, audio to hear and any changes it saved. Production edits wait for `cue apply`. Preparing an order saves it when the run succeeds and takes no funds.
- `cue apply` commits exactly what was previewed. If something the script used has changed since, it refuses and says what.
- `cue eval` returns the value of one expression and can't change anything.
- A script reads only the files named with `--file`.

To correct a story, stage `project.source("story").set_text(files["story"].text)` in a new run with the revised file. Existing scenes keep the exact source revision they cited. To update just the opening citation, stage `project.scene("01").set_source(project.source("story"))`. That leaves its dialogue intact.

A script can’t spend money, permit the use of a voice or record a producer’s decision. Use `cue apply --permit-generation` for voice permissions and `cue attest` to report a producer’s decision. Spending requires a separate grant and submission. `cue help policy` explains who decides what.

`cue listen` fetches a page of audio, `cue check` and `cue render` measure and produce the finished program, and `cue export` writes a copy. Fetching audio does not mark it heard. Use `cue attest heard` only for audio you actually played and heard.

Run `cue next` from the project directory at the start of each session. Explore the work with `cue eval 'project.status()'`. Run `cue help adapt` for writing examples, `cue help cast` for auditions and `cue help assemble` for the final mix.

## Connect an MCP client

Start `cue mcp` from a project directory as a stdio server. It offers three tools. Pass an expression as `expr` to `eval`, Starlark text as `script` to `run`, or an audio reference as `ref` to `listen`. Use the optional `project` argument to select another project. An MCP preview returns the same saved change ID you can use with `cue apply` in the CLI.

The first result item contains the command’s JSON text. A failed call returns a tool error and leaves the server ready for the next call. WAV attachments from the current call follow in playback order up to a total of 10 MB. If an attachment does not fit, the response identifies the omitted audio by ID.

## Copies and backups

From the directory containing `my-play`, run `cue init alternate --from my-play` to try a different direction. This independent project keeps committed production material and starts with a zero budget. Pending changes, orders and spending stay in the original.

Use `cue --project my-play storage --verify` to check stored media. To preserve the whole project including its ledger, run `cue --project my-play storage --backup my-backup`. Both copies share one project identity. **Continue ordering in only one copy** because each has its own record of spending. Using the backup for purchases requires a new order and grant.

## Spending

After applying the opening, prepare an audition for Iris from the directory containing `my-play`. This saves an order without contacting a provider or placing a hold.

```sh
bin/cue --project my-play run -e 'line = project.scene("01").line("iris-01")
request = production.audition(project.voice("iris"), line)
report(production.order([request], label="Iris audition"))'
```

Inspect the order in `reports[0]`. Only `cue submit` places a paid order. It needs a key (`OPENROUTER_API_KEY` or `FAL_KEY`), a project budget, and a grant for that exact order. From inside the project, substitute your own order ID and authorized amounts in the example below. **Submitting can incur real charges.**

```sh
cue budget 5000000
cue grant order_19 --reserve 60000 --reason "The producer approved the auditions."
cue submit order_19
cue sync
```

Amounts are in millionths of a US dollar, so the budget here is $5. Running `submit` again continues an interrupted order and never resends a part for which it already stored a hold. `cue sync` collects results, charges and prices from the providers without ordering anything.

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
