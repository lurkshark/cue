# Cue

A portable audio production tool for an agent working with a producer. The goal is to get from a story to a drama, hear a problem, repair it without losing a good performance and leave enough evidence for the next session.

**Offline listening and repair.** Cue can keep one story, brief, single-voice scene and external PCM WAV take. A director can request a labeled passage, listen through a local player, record an observation and reopen the project to find the first uncovered interval. Cite a report, compare independent cuts with a small Starlark recipe, save alternatives, install one exact choice and verify or undo it in another process. Generation remains future work.

## Try the signal exercise

Run from the checkout with Go installed. The included recording contains only the ferry signal. The following example uses it as a temporary take.

```sh
work=$(mktemp -d)
CGO_ENABLED=0 go build -o "$work/cue" .
"$work/cue" help
"$work/cue" init "$work/play"
"$work/cue" --project "$work/play" import source testdata/first-listen/story.txt --id story
"$work/cue" --project "$work/play" brief --approach faithful --audience adults --strategy integrated --sound "Two quick strikes, then wait a second before the third."
"$work/cue" --project "$work/play" scene '{"id":"ferry","voice":{"id":"n","name":"Dispatcher"},"cues":[{"id":"signal","sound":"The ferry bell"},{"id":"line","speaker":"n","text":"That was the Dawn."}]}'
"$work/cue" --project "$work/play" import take testdata/first-listen/signal.wav
mkdir "$work/play/notes"
(cd "$work/play/notes" && "$work/cue" next)
"$work/cue" --project "$work/play" review take:performance 0 153601 --out "$work/listen.wav"
```

Listen to the returned file. The next example fills in the returned `note_args` once. For a partial listen substitute the range you actually heard and your observation. Use the same project override or run inside the production. `cue next` resumes the review and `cue show notes` recovers this revision’s observations. Coverage and approval are separate.

## Hear and choose a repair

Continue in the same shell. The commands below use Python 3 only to read JSON fields. The executable needs no Python runtime. Listen to the whole raw WAV before reporting the whole range. If the three strikes sound evenly spaced, try the following. Substitute your own observations.

```sh
cue_play() { "$work/cue" --project "$work/play" "$@"; }
rev=$(cue_play next | python3 -c 'import sys,json; print(json.load(sys.stdin)["revision"])')
cue_play review take:performance --heard 0 153601 --note "Three evenly spaced strikes." --revision "$rev"
cue_play issue 1 --revision "$rev" --expect "One second after strike two." --compare "Insert room to keep the pitch. A retake risks changing it. Accepting the rhythm loses the signal."
cue_play run examples/ferry.star --room testdata/first-listen/room.wav --out "$work/compare"
```

Listen to `1.wav`, `2.wav` and `3.wav` in the returned directory. The [recipe](examples/ferry.star) holds the first two strikes fixed and inserts 500, 750 or 1,000 ms at frame 42,000. Listen for a break in the hum and for the final ring. Preview leaves the project alone. Freeze the three options to hand off the decision.

```sh
cue_play run --propose examples/ferry.star --room testdata/first-listen/room.wav
(cd "$work/play/notes" && "$work/cue" next && "$work/cue" show issue)
id=$(cue_play next | python3 -c 'import sys,json; print(json.load(sys.stdin)["proposal_ids"][1])')
cue_play review "$id" --out "$work/middle.wav"
cmp "$work/compare/2.wav" "$work/middle.wav"
```

Listen to the frozen choice. If the middle timing works for you under delegated discretion, apply its exact ID. Give your own reason. Listen again to the committed WAV before using its `verify_args` with `pass` or `fail` and your observation. Only report the interval you heard.

```sh
cue_play apply "$id" --reason "The middle pause gives the last ring a full second and keeps the pitch."
cue_play review edit --out "$work/committed.wav"
cmp "$work/middle.wav" "$work/committed.wav"
cue_play next
cue_play show "$id"
```

After listening, use the actual verdict and observed range. For example, if the whole render passed your check, the commands below record that result and reopen it.

```sh
rev=$(cue_play next | python3 -c 'import sys,json; print(json.load(sys.stdin)["revision"])')
cue_play verify "$id" --revision "$rev" --heard 0 189601 --result pass --note "The third ring stands apart. No obvious click or break in the quiet tail."
(cd "$work/play/notes" && "$work/cue" next)
```

A new session needs just the production directory and Cue. Run `cue next` inside it. Use `cue show ID` for the original observation, alternatives, choice and checks. The receipt records the state at application. The current verdict can change while human approval stays pending. Use `cue undo ID --revision REV --reason TEXT` to restore raw. An old successful apply returns its receipt and cannot redo an undone edit.

See `cue repair --help` for consultative decisions and single-option direct apply. Use trusted local recipes only. Editing supports 24 or 48 kHz mono or stereo PCM16 and hard joins. Cut in quiet material and listen across the seam. See the [listening report](docs/listening-trial.md) for measured results and limits.

## Development

**[Start here as the coding agent](HANDOFF.md)** · [System contract](SYSTEM.md) · [Build order](docs/roadmap.md) · [Acceptance exercises](docs/acceptance.md)

| Question | Read |
| --- | --- |
| What is Cue trying to do? | [Product design](docs/cue-design.md), especially sections 1–3 and 12 |
| What did earlier productions actually show? | [Research](docs/cue-research.md) and [later production results](docs/cue-research.md#later-productions) |
| Which parts of the prototype are useful? | [Implementation notes and evidence map](docs/field-guide.md) |
| What can I work on now? | `fireweed status`, `fireweed list` and `fireweed show cue --projected` |

The existing repository [license](LICENSE) is unchanged. Historical recordings and prototype sources live outside this checkout. The [first listening exercise](testdata/first-listen/brief.md) works without them.
