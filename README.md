# Cue

A portable audio production tool for an agent working with a producer. The goal is to get from a story to a drama, hear a problem, repair it without losing a good performance and leave enough evidence for the next session.

**Offline listening.** Cue can keep one story, brief, single-voice scene and external PCM WAV take. A director can request a labeled passage, listen through a local player, record an observation and reopen the project to find the first uncovered interval. Editing, hosted scripts and generation remain future work.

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

Listen to the returned file. Use the returned `note_args` with your observation in place of `NOTE` and the range you actually heard. Use the same project override or run inside the production. `cue next` resumes the review and `cue show notes` recovers this revision’s observations. Coverage and approval are separate.

## Development

**[Start here as the coding agent](HANDOFF.md)** · [System contract](SYSTEM.md) · [Build order](docs/roadmap.md) · [Acceptance exercises](docs/acceptance.md)

| Question | Read |
| --- | --- |
| What is Cue trying to do? | [Product design](docs/cue-design.md), especially sections 1–3 and 12 |
| What did earlier productions actually show? | [Research](docs/cue-research.md) and [later production results](docs/cue-research.md#later-productions) |
| Which parts of the prototype are useful? | [Implementation notes and evidence map](docs/field-guide.md) |
| What can I work on now? | `fireweed status`, `fireweed list` and `fireweed show cue --projected` |

The existing repository [license](LICENSE) is unchanged. Historical recordings and prototype sources live outside this checkout. The [first listening exercise](testdata/first-listen/brief.md) works without them.
