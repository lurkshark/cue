# Cue · A production you operate with code

**Design proposal** · Greenfield audio production system · For product designers, agent developers and implementers

## The decision

Build one portable executable with **one language for the work and a few commands for its effects**. An agent writes a Starlark script to read the project, edit it, compare versions, prepare orders and record its own decisions. Every run is a preview and saves what it staged under an ID. `cue apply ID` commits exactly that. The other commands play audio, do long jobs, spend money, write files and record what happened outside Cue.

**The unit of interaction is a decision.** If an agent needs to hear three versions of a repair before choosing one, Cue prepares all three in one invocation. The agent listens, makes or requests the decision, then applies the exact version it heard.

**The first release should help an agent make a better drama with less producer intervention.** Start with one complete path from source to a listenable scene. Let the agent find a problem, hear alternatives, keep a strong performance and hand off the result. Add infrastructure when a production exposes a concrete obstacle.

Running a script never buys a recording, changes the production or grants the producer's approval.

This is a greenfield proposal. Nobody depends on Cue yet, so the interface has no compatibility to keep. Commands and examples describe the intended product. Python highlighting is used for Starlark. The authored changes define what has been built. Model token savings remain unproven.

**Reading paths**

- For the agent experience, start with [commands](#3-the-command-surface), [working copies](#4-working-with-code) and [the bell repair](#8-a-worked-editorial-decision).
- For the production workflow, follow [authoring and casting](#5-from-source-to-a-recorded-scene), [editing and delivery](#6-editing-timing-and-delivery) and [listening](#7-listening-and-review).
- For implementation decisions, see [production state](#9-project-management-as-code), [authority and recovery](#10-state-authority-and-recovery), [host architecture](#11-host-architecture) and [release priorities](#12-implementation-sequence).

### What the first minute feels like

```sh
cue next
cue eval '[s.id for s in project.scenes if s.stale]'
cue help Audio
cue help Audio.insert
```

From anywhere inside a project, an agent can ask what needs attention, discover one family of functions and look up the operation it needs. Here it wants to compare three pauses before a bicycle bell's last strike.

```sh
cue run - <<'STAR'
take = project.scene("01").take("performance").audio
room = take.clip(33400, 34050)

def compare_gaps():
    for extra_ms in [400, 550, 600]:
        material = room.clip(0, extra_ms + 40)
        trial = take.insert(13950, material, crossfade_ms=20)
        listen(trial.clip(12700, 15900), label="+%d ms" % extra_ms)

compare_gaps()
STAR
```

The host can reuse decoded audio across the edits and return three labeled previews. The script handles no temporary filenames, sample arrays, or intermediate edit documents. Later sections show how to turn those previews into changes that can be applied.

## 1. Product contract

Cue's primary user is an agent working with a producer. The producer supplies creative intent and sets boundaries. The agent interprets material, directs performances, listens and exercises judgment. Cue manages production facts, executes operations, enforces constraints and preserves evidence across sessions.

The general pattern applies to domains beyond audio. Give the agent a few stable entry points, typed objects it can compose, a way to select what comes back and an explicit boundary for lasting effects. Audio is a useful test because the objects are large, quality depends on listening, and some actions cost money.

| Design goal | Observable behavior |
| --- | --- |
| Economical interaction | A query across 100 scenes can return two exceptions. The other 98 scenes stay out of the conversation. |
| Expressiveness | An agent can invent an audition, a continuity check or a batch transformation without adding a command. |
| Discoverability | A new agent can start with `cue next` and learn just the operations needed for its current task. |
| Continuity | A fresh session can explain what changed, why it changed, what was heard and what still needs a decision. |
| Trust | What the agent previewed is what gets committed. Nothing else changes the production. |
| Portability | The Go executable includes the interpreter, local audio tools, storage, help and built-in recipes. Local work needs no daemon or external scripting runtime. |

The initial product excludes a graphical editor, arbitrary native extensions, an interactive interpreter session and general-purpose shell access inside scripts. Provider access is optional. A local project can be inspected, edited, reviewed and rendered offline.

## 2. Scripts do the work, commands have the effects

| The agent wants to… | It uses |
| --- | --- |
| Find out what to do | `cue next` |
| Ask anything about the project | `cue eval` |
| Edit, compare, prepare an order, or record its own decision | `cue run`, then `cue apply` for the result it wants |
| Hear something | `cue listen` |
| Process a whole production | `cue check`, `cue render` |
| Spend money | `cue budget`, `cue grant`, `cue submit`, `cue sync` |
| Record what happened outside Cue | `cue attest` |

**Each operation has one home.** There is no command that edits a scene and no script function that spends. An agent never has to choose between two ways to do the same thing, and learning the script API is learning the production.

**A script has no effect.** It can be stopped, repeated or thrown away. An effect that can't be undone, reaches outside the project or can outlast a script therefore needs a command.

**Rule for adding a command.** It must have an effect that a script can't have. A frequent task isn't a reason. It gets a better script function or a built-in recipe.

### Why host a language?

Shell pipelines already handle batching and filtering well. They remain a good choice when a command produces all the data needed for the next operation. Hosting becomes valuable when intermediate values are expensive to serialize, multiple operations need a consistent view of state, or a result needs to carry its provenance into a later decision. One Starlark invocation can keep an audio graph, exact timing and a project snapshot together.

The cost is a second syntax to learn, an interpreter to constrain and a public programming API to maintain. Choose a small Starlark dialect with functions, comprehensions, loops and explicit host objects. Give the language no ambient access to the operating system. Keep the same help and error vocabulary in scripts and commands. If a routine task takes more than one line of script, the API is missing a function.

**What counts toward token efficiency?** Charge the whole interaction, including discovery, program text, errors, intermediate results and follow-up questions. Measure what reaches the model after any local filtering. A short command and a script should both be able to request the same compact view of a familiar object. Prefer a script when the agent needs to define a new view, combine objects, or reuse a calculation. Audio that the agent must actually hear still consumes listening capacity.

## 3. The command surface

```text
Work
  cue next [REF]                      Show the next decision and what is needed to make it
  cue help [TOPIC|SYMBOL]             Learn a workflow, or look up a script operation
  cue eval EXPR                       Return the value of one expression
  cue run FILE | - | -e CODE | @NAME  Preview a script and save what it staged
  cue apply CHANGE --reason TEXT      Commit one saved change

Hear and process
  cue listen REF|HANDLE               Play or fetch audio, one page at a time
  cue check [REF ...]                 Verify recordings and measure the program
  cue render [REF ...]                Compute finished audio and return its ID

Order recordings
  cue budget [MICROS]                 Show or set the project's spending limit
  cue grant ORDER --reserve MICROS    Record permission to buy an exact order
  cue submit ORDER                    Send an order, or continue one
  cue sync                            Collect results, charges and prices from providers

Connect
  cue init PATH                       Create a project
  cue attest KIND ...                 Record something heard, decided or charged outside Cue
  cue export REF PATH                 Write a copy to an explicit destination
  cue storage                         Verify, back up or clear stored files
  cue mcp                             Offer eval, run and listen to an agent that accepts audio
```

These 17 commands are the whole surface. `--project PATH` works with all of them. `eval` and `run` accept `--file NAME=PATH` for each file a script may read and `--arg NAME=VALUE` for other inputs. There are no draft, plan or report files. A script holds those values and Cue saves the result.

**Files.** A script reads only the files named on the command line, as `files["name"].audio`, `.text` or `.json`. This is how a story, a recording or a sound enters a project, and it works for a loose file outside any project.

```sh
cue eval --file rough=take3.wav 'review.analyze(files["rough"].audio)'
```

**Statements about the outside world.** `cue attest` records what Cue can't observe. Everything it records is labeled as reported by the agent.

```sh
cue attest heard a_12 --note "Opening line is clear."
cue attest decision delivery:d_3 approve --reason "The producer accepted the final mix."
cue attest charge part:p_28 41200 --reason "From the provider's invoice."
```

A script records the agent's own decisions and `cue attest decision` records the producer's. The two can't be confused, so neither takes an actor flag. `--revision` names the version the producer reviewed, and Cue refuses if it has changed since.

**Orders.** A script prepares an order with any number of recordings. One grant covers it, and each recording has its own hold within that grant. `cue submit` sends the parts that are still needed, a few at a time, and reports progress. Running it again continues after an interruption. It never resends a request that a provider may already have accepted. `cue sync` only reads from providers.

### Project discovery

Every command uses a single resolver before opening state.

1. An explicit `--project PATH` names the exact root. Fail if invalid, even if the working directory belongs to another project.
2. Otherwise, walk from the physical working directory toward the filesystem root. Select the nearest `.cue/project.json` marker. A nested production wins. Stop with a diagnostic if a marker is malformed or unreadable.
3. Create the marker at initialization, before the first onboarding answer. An interrupted interview is a discoverable project.
4. Outside a project, keep help, initialization and expressions over named files available. For other operations report `NO_PROJECT` with an example of `--project`. Never initialize implicitly.

Paths for a script, `--file` or an export resolve against the caller's working directory. References inside a script resolve through the selected project's catalog. A script's location never changes its target. Results identify the selected project and revision so an agent can catch a mistaken working directory.

Resolve the root once per invocation. Keep object IDs independent of directory names. Creating a folder called `01` must leave the meaning of `scene:01` unchanged. If an inner project is still in intake, offer its next question and keep the enclosing production out of scope. Test these rules with the same operation from the root, a nested folder, and a different project with an explicit override.

```sh
cue --project ./post run ./post/recipes/check.star
cd post/recipes
cue next
cue eval 'project.title'
```

### Progressive guidance

After a context reset, `cue next` leads with the current or last playable delivery and one actionable decision. State why it matters, who may act, what has already been heard and what still needs attention. Offer a few relevant symbols. Intake, an uncertain provider job, an interrupted listening pass and a defect each have a useful next step.

For example, after a producer asks for a change to an existing mix, the agent might see the following response.

```json
{
  "project": "post",
  "revision": "r42",
  "delivery": {"audio": "a_41", "current": true, "published": false},
  "review": {"heard": ["clip:original-bell"], "remaining": ["issue:signal"]},
  "editorial": {"issue": "signal", "remedy": "edit", "status": "selected"},
  "approvals": {"pending": 5, "blocking": "publication"},
  "task": "Compare pauses before the third strike",
  "reason": "The producer wants two quick strikes followed by a longer pause.",
  "policy": "delegated",
  "learn": ["cue help Audio.insert", "cue help review"]
}
```

Prioritize work the agent can safely continue. Surface required producer decisions when they block the requested action. An outstanding approval for an earlier scene should remain visible without hiding a finished mix or an authorized correction. `project.status()` returns the [four dimensions of progress](#four-views-of-production-progress) for any scene or the whole production. When the next step is a script, `next` returns one that runs as it stands or marks what to fill in.

`cue help` teaches both the process and the syntax, and searches both. A single registry describes each operation's signature, units, effects, return type, error codes and a short runnable example. The registry supplies both the Starlark bindings and reference documentation. `cue help` first shows the shape of a production, one working script and the namespaces. `cue help Audio.insert` explains one method.

Include valid ranges, defaults, timing coordinates, and mutually exclusive options in symbol help. Distinguish a pause before a cut from the gap between scenes. Validate each operation as soon as its arguments are known, before decoding or rendering unrelated audio. A bad reflection delay should identify the placement, supplied value, and allowed range in the first diagnostic. Test examples at the documented boundaries.

During intake, the same mechanism asks one meaningful question at a time. Store the source, audience, fidelity to the text, speaker intentions and sound palette as they become known. Present integrated and layered approaches in terms of creative consequences before asking the producer to choose. In an integrated production the model performs a complete scene. In a layered production, dialogue, effects, and ambient sound can be replaced and mixed independently. The chosen strategy contributes stage-specific instructions. A separate request builder turns the agreed script and direction into a model prompt.

## 4. Working with code

The Go host embeds Starlark. Each invocation starts with a clean interpreter, an identified project revision, and the files and arguments named on the command line. File and stdin execution have the same semantics. Use functions for loops and branches. Across runs, agents share project state, saved recipes, and artifact IDs. Interpreter variables disappear.

### Preview, then apply

| Invocation | Behavior on success |
| --- | --- |
| `cue eval EXPR` | Return the value of one expression. It can't stage anything. |
| `cue run FILE` | Return reports, auditions and impact. Save the staged edits as a change and return its ID. |
| `cue apply CHANGE --reason TEXT` | Commit that change in one transaction and return a receipt. |

**One way to commit.** `run` has no modes. A change holds the finished edits and their audio, so `apply` doesn't run the script again. The agent commits what it saw and heard, and a preview can't pass where applying would fail for the same project. A saved change has no effect and expires if nobody applies it.

**Apply is safe to repeat.** Applying the same change twice returns the first receipt. If anything the script read or changed has since changed, `apply` refuses and names it, and the agent runs the script again. Unrelated work doesn't get in the way. No retry key is needed.

**Alternatives are several changes from one run.** `project.candidate(label)` captures the working copy as its own change. Applying one retires its siblings. There is no separate step to save or nominate it.

**The agent's decisions are part of a change.** `project.decide(target, verdict, reason)` stages an approval, a request for revision or a note. The preview lists each one with its target, reason, what has been heard and what still blocks it. Applying the change records decisions about exactly those versions, so there are no tokens to copy.

- Each decision names one target and has its own reason. There is no "approve all".
- A change can't approve something it also edits.
- A script's decisions are always the agent's. The project policy says which ones need the producer.

**Listening leaves the edit alone.** Auditioning alternatives never selects one. A run that only listens saves no change.

### What a script sees

The variable `project` is a private working copy. `project.base` is the immutable starting snapshot. Project entities such as scenes, voice cards, and placements are editable handles. Reads through those handles immediately see earlier changes, including derived values such as duration, stale status, and review impact. A collection enumerates its membership at the time iteration starts.

Audio, historical revisions, compiled requests, and captured candidates are immutable values. A rendered value keeps the inputs it had when requested, even if the script edits the scene again. Accessing an old scene through `project.base` can never modify the working copy.

```python
scene = project.scene("02")
before = project.base.scene("02").mix.render()
placement = scene.placement("shop-bell")
placement.adjust_gain(-2)
after = scene.mix.render()

listen(review.compare(before, after, around=placement.id), label="Shop window")
report(project.impact().summary())
```

Here `before` and `after` are separate values. The review helper resolves the placement ID in both render manifests. If a change has no usable comparison point, it asks for explicit time ranges. No mix file needs to pass through the model's context.

### One vocabulary for every object

The same words do the same thing on a scene, a program and a voice.

- **Find.** `project.scenes` is a collection and `project.scene("01")` is one member. The same goes for voices, sources, sounds, takes, issues, renders and orders.
- **Edit.** A method on an object changes that object. `add_`, `set_` and `remove` mean what they say. No edit is a dictionary that the script takes apart, changes and hands back.
- **Place.** `scene.place(...)` and `program.place(...)` take the same arguments and return the same placement.
- **Order.** `project.scenes` is the playback order. The program has no order of its own.
- **Time.** A plain number is milliseconds. `frames(n)` gives an exact position anywhere a time is accepted, so no method needs a second version for frames.
- **Pin.** Cue remembers which performance a timed edit was made for. If that performance changes, the edit is flagged until the agent accepts or changes its timing. Scripts never handle digests.

```python
program = project.program
program.set_order(["01", "03", "02"])
program.set_gap(before="03", ms=1200)
program.overlap("03", "02", ms=400)
program.place(project.sound("coda").audio, id="coda", after=project.scene("02"), offset_ms=950)
program.set_delivery(loudness=-16, true_peak=-1)
```

Delivery settings belong to the program. `cue check` and `cue render` use them, so a check and a render can't disagree.

### Audio is a description until it is needed

An audio value records how to make a sound. Cue decodes only what is played or measured, and keeps finished parts for the next run. Clipping ten seconds from an hour-long program costs about ten seconds of audio, plus any earlier processing that is still audible. Saving an edit decodes nothing. Script limits therefore restrict how much a script hears or measures, and not how long the production is.

Measuring or rendering all of a long program can outlast a script. `cue check` and `cue render` do that against a committed revision, report progress on stderr and reuse finished parts when repeated. A script that runs out of budget gets an error that names the command to use.

### Small vocabulary, predictable output

| Entry point | Principal values and operations |
| --- | --- |
| `project` | Status, brief, sources, voices, scenes, sounds, glossary, program, revisions, issues, decisions, and impact |
| `scene` and `program` | Order, timing, placements, takes, edits, mix, and delivery settings |
| `audio` and `Audio` | Clip, insert, concatenate, crossfade, envelope, filters, reflections, pan, and mix |
| `review` | Peaks, quiet regions, tones, attacks, joins, comparisons, occurrences, and reels |
| `production` | Compile, read prompts, check reuse, estimate, and prepare an order |
| `files`, `args` | The inputs named on the command line |
| `report`, `listen` | Return selected data or present media |

Required ID lookups fail with a typed diagnostic and nearby valid IDs. Optional relationships can return `None`. Collections have stable order. `cue eval` exposes pure inspection operations and excludes mutations, output functions, artifact creation, and remote work.

```sh
cue eval 'project.title'
cue eval '[s.id for s in project.scenes if s.stale]'
cue eval 'project.scenes.summary(fields=["id", "title", "status"])'
```

In scripts, `report(value)` uses the same encoder as `eval`. Primitive values stay JSON values. A domain object defaults to identity, type, and revision. A collection defaults to a bounded page of summaries. Select fields to get a compact table. Scripts can pass a list of fields directly to `report`.

```python
report(project.scenes, fields=["id", "title", "status"])
```

```json
{
  "project": "post",
  "revision": "r42",
  "reports": [{
    "fields": ["id", "title", "status"],
    "rows": [["01", "Sorting Office", "review"], ["02", "Shop", "ready"]],
    "total": 5,
    "next": "page_3"
  }]
}
```

Only requested values and a small execution summary reach stdout. Results exclude sample arrays, embedded references, full scripts, and model prompts unless explicitly requested through appropriate operations. `listen` returns a handle, label, range, duration, and source identity. An audio-capable transport can attach media. A text client can fetch a handle with `cue listen`. Through `cue mcp`, the audio of a preview arrives with its result.

Cue limits text and media separately. Return omitted counts and a snapshot-bound continuation retrievable through `cue eval 'page("page_3")'`. Expiration requires rerunning the query. Errors return a structured diagnostic and a nonzero exit status. Human-readable progress goes to stderr.

Size the whole encoded response against the receiving transport's byte limit, including metadata and encoding overhead. If the budget is unknown or audio would overflow it, return labeled handles with expiration times. The [listening contract](#7-listening-and-review) applies to both commands and scripts.

## 5. From source to a recorded scene

### Create the production

```sh
cue init post
cd post
cue run --file story=../story.txt opening.star
cue apply change_1 --reason "Draft the opening"
```

The agent conducts intake with the producer and saves answers as they become known. `cue next` asks for the earliest one that is missing. The project remains resumable if some choices are open. This is `opening.star`.

```python
story = project.add_source("story", files["story"].text)
project.brief.update(
    title="The Sunday Post",
    treatment="Faithful radio adaptation",
    audience="Adults",
    sound="Unscored. Two quick strikes, a pause, then one.",
)
project.set_strategy("integrated-scene@2")
iris = project.add_voice("iris", name="Iris", direction="Warm, dry Yorkshire delivery.")
scene = project.add_scene("01", title="Sorting Office", source=story)
scene.set_location("office", exterior=False)
scene.say(iris, "Dad had a particular way of ringing the bell.", id="iris-01")
scene.effect("bell", description="Two quick strikes, a pause, then one.", id="signal")
scene.pause(800, id="wait")
report(scene.script.summary())
```

A voice can be a narrator or an interviewee. A character association is optional. A scripted effect expresses intent. A placement attaches actual recorded sound to a timeline. An integrated performance may contain the intended effect already. Cue should make the distinction visible before an agent adds another copy.

Long dialogue passages can use a compact text form. Both authoring styles produce the same ordered, addressable cues. This alternative replaces the draft above.

```python
scene = project.scene("01")
scene.set_script("""
@iris #iris-01
Dad had a particular way of ringing the bell.

[effect bell #signal] Two quick strikes, a pause, then one.
[pause 800ms #wait]
""")
```

Cue IDs survive wording changes. An unknown speaker ID, malformed directive, duplicate cue ID, or ambiguous replacement produces a line-specific error. Multiple turns by the same speaker are valid. Updating text by cue ID preserves unrelated direction and anchors. Removing a referenced cue flags its dependents for review.

### Check pronunciations across the cast

Build the glossary as each batch of scenes is adapted. Include people, places, organizations, named objects, coined words, abbreviations and ordinary words with an unusual reading. Suggest likely terms from the text and allow additions with any capitalization. Preserve the script spelling. Record the intended sound and any spoken spelling the chosen model needs.

1. **Find the uses.** Show every matching scene, cue, speaker and surrounding phrase. Pass known aliases and inflections to `find(term, also=[...])`. Let the agent distinguish different meanings or intentional variants before changing a global reading.
2. **Offer a check at estimate time.** For a new term or speaker, surface relevant casting samples, prior checks and recorded performances. Distinguish available audio from a listener’s observations. If another sample would help, quote a short contextual excerpt in the selected voice. Show the actual prompt and separate price. Keep optional tests out of the scene total. The agent can proceed without buying a test.
3. **Compare the performances.** Once another speaker records the term, offer a [labeled comparison](#compare-performances). A shared prompt or transcript spelling gives no assurance that the vowels agree. Check the edited result when the words change.
4. **Keep the decision in context.** Record the intended reading, any accepted exception, who chose it and which performances it covers. A later correction can supersede that exception. Show the affected lines and smallest replacement jobs before requesting a retake. An integrated recording may require a whole new scene. Prefer a reversible repair when it preserves the performance and survives listening.

The production trial exposed both a proper name and a lowercase word. Repeat this check as new dialogue arrives, without requiring a project-wide audition before production can start.

### Cast and record

Estimate the entire directed script before voice attachments. Flag incomplete totals and exclude optional purchases and retries. On The Tower of the Elephant, all 15 pre-casting scene forecasts matched the later estimates. The first pass actually cost $2.9773 against a $3.422125 forecast.

An audition, a performance, and an isolated effect follow the same request lifecycle. The agent first inspects a draft with strategy-specific guidance. Compiling a request freezes the prompt, model, routing, and permitted attachment identities. Preparing an order makes no provider call.

```python
iris = project.voice("iris")
line = project.scene("01").line("iris-01")
request = production.audition(iris, line)
report(request.summary())
order = production.order([request])
report(order.summary())
```

An order lists its requests with their reuse status, estimate and uncertainty, and gives an ID, expiration and suggested reservation. Only an order whose inputs match the committed project can be submitted. One based on unapplied changes is an estimate. A changed prompt or attachment requires a new order. With independent spending authority, the agent can order and inspect the result.

```sh
cue grant order_19 --reserve 60000 --reason "The producer approved the auditions."
cue submit order_19
cue listen take:t_12
```

After listening and obtaining permission to use a clip for generation, the agent assigns the selected reference in a script and applies it with `--permit-generation iris`. The flag records permission to send that recording to a provider, which a script can't give.

```python
iris = project.voice("iris")
iris.set_reference(project.take("t_12"))
report(project.impact().summary())
```

A listening-only reference never enters a model request. Compile the scene from the committed script and voice references. `production.compile(scene)` returns one or more requests according to the strategy. Inspect and order the missing ones. Previously verified recordings with matching inputs remain reusable. A returned take has a stable ID. Use `scene.select_take("performance", project.take("t_43"))` to select it after review. Layered strategies expose role IDs for dialogue, individual effects, and ambient tracks.

For offline work, `scene.add_take("performance", files["take"].audio, id="local-01")` registers an external recording with local provenance. The original file is kept unchanged. The agent can select that recording without a provider receipt. Cue must distinguish an imported recording from a verified response to a particular request.

## 6. Editing, timing, and delivery

### Pick the right stage

| Value | Meaning |
| --- | --- |
| `scene.take("performance").audio` | Immutable selected recording in its original time coordinates |
| `scene.edit.audio` | The corrected performance after source edits. In a layered scene, address each track's edit explicitly. |
| `scene.mix.render()` | Scene timeline including placements, envelopes, and treatments |
| `project.program.render()` | Assembled scenes with transitions and chapter positions |
| `project.program.master()` | Delivery processing with the program's loudness and peak settings |

Each rendered value carries its input revisions and a timing map. An effect treatment acts on the supplied signal. Filtering a mixed performance affects the entire mix. Independent control of embedded sources would require separate recordings or additional processing outside the first release.

### Timing contracts

Edit ranges include the start and exclude the end. Use integer milliseconds by default and explicit frame arguments for sample-accurate work. Keep the original media and sample rate. Resolve positions to the 48 kHz stereo working timeline once, preserving exact frame offsets through nested edits. Reject invalid bounds and conflicting time arguments. The API names the coordinate space for every reported time.

Every placement has an explicit anchor. A cue-relative anchor requires a verified mapping from the cue to audio. An estimated transcript location is a suggestion until confirmed.

```python
scene = project.scene("02")
bell = project.sound("bell").audio
scene.place(bell, id="shop-bell", after=scene.line("iris-04"), offset_ms=250)
```

| Anchor | Meaning | After a 400 ms deletion earlier in the scene |
| --- | --- | --- |
| `at_ms=15480` | Absolute scene time | Remains at 15,480 ms |
| `after=scene.line("iris-04"), offset_ms=250` | End of that line plus a delay | Moves 400 ms earlier if the line moves intact |
| `at=take.marker("door-opens")` | A point in a specific source recording | Follows that source frame through the edit map |

Insertion or deletion shifts later source content. Existing placements follow their own anchors. A cut through a referenced word, a removed or duplicated marker, or a replacement take without a verified mapping causes an unresolved anchor. Show the issue in `project.impact()` and block final rendering until resolved. Preserve the last good render. Program-level absolute positions use the program timeline and are distinct from scene positions.

### Processing defaults

- `audio.gain(db)` and `placement.adjust_gain(db)` add decibels. `placement.set_gain(db)` replaces the placement's gain. Panning and filters return new audio values.
- An insertion with two overlapping crossfades of length `f` adds `material.duration_ms - 2*f` to the timeline. The default crossfade is equal-power. Reject overlaps longer than the available material.
- Preserve the audible onset by compensating for processing latency. Intentional delays and reflections retain their programmed offsets. Include decay in the rendered extent. Concatenation begins after the previous audible tail unless an overlap or explicit trim is requested.
- Preserve mix levels by default. Report overloads before encoding. Refuse a clipped delivery until gain, limiting, or an explicit mastering profile addresses it. Any preview attenuation is reported.
- A partial render includes the necessary processing history. A requested excerpt of a frozen mix must match the corresponding frames of a full render under the same settings.

### Four separate operations

| Operation | Effect |
| --- | --- |
| `render()` or `cue render` | Compute immutable audio. The command keeps the result and returns its ID. |
| `listen()` or `cue listen` | Present or fetch a labeled excerpt for review. Playback conveys no approval. |
| `cue export REF PATH` | Write a copy to a caller-selected path. Refuse accidental overwrite. |
| `project.publish(render)` | Stage an official local delivery after checking the revision, open issues, and required approvals. No external upload occurs. |

Scripts may compute and audition values. Export and publication are separate explicit actions. Only a render of a committed revision can be published.

## 7. Listening and review

An agent needs to answer three questions by ear. Has it heard enough of the production? What went wrong at a particular moment? Which performance or repair works best? Use the same review tools for a take, an edited scene, a candidate and a delivered program. Keep the stage and time coordinates visible.

### Cover a recording

```sh
cue listen take:t_43 --page 1
cue attest heard a_12 --note "Opening line is clear."
```

Resolve the matched audio directly. Prepare overlapping pages once per audio identity and review settings. Return a compact page with the source revision, actual interval, relevant cue IDs, audio handle and next-page instruction. Reuse prepared audio across processes. Page numbers are navigation aids. Store any reported interval against the exact recording and its time coordinates.

The second command records a listener’s explicit observation. The handle `a_12` from the page identifies the exact audio and range. Use it only after hearing all of it. An agent may cover several pages before recording a note. Resume from reported intervals, merging overlaps without counting them twice. If the listener supplied no evidence, show coverage as unknown. A playback request, successful transfer or truncated response cannot mark a range heard. No per-page acknowledgment or persistent playback cursor is required.

### Investigate a moment

Start with a cue, a waveform feature, a transcript difference or a listener's timestamp. Play the passage with surrounding words and room decay. Let the agent extend or trim it without repeating the full edit. Preserve the scene, source identity, original and edited ranges where known, expected result and listener observation. An estimate remains a hint until checked by ear.

If the listener identifies a defect, pause for a remedy decision under the editorial policy. Compare a reversible edit, regeneration with revised direction and acceptance where appropriate. Weigh quality, continuity, cost and the risk of losing a good performance. After the change, replay the committed passage in context and record the outcome separately from approval.

### Compare performances

Preserve a named performance together with the matching script before revising direction. Offer direct comparison of earlier takes, current raw audio and committed edits with per-reading windows. Keep recall separate from activating a live scene. Switching scripts requires an exact request and verified audio. Block incompatible finishing edits. A human decision about the delivered program need not cover its component takes.

```sh
cue run @builtin/compare-term --arg term=Nycea
cue run @builtin/compare-term --arg term=lamia --arg 'at=[["15", "h6", 30100, 37580], ["16", "c5", 25400, 28900]]'
```

Find the dialogue even without a transcript. Label each match with its speaker, scene, cue, neighboring lines, audio identity, stage and timing source. Offer estimated ranges when available. The second example supplies scene-local milliseconds for two cues. After a cut, use a verified time map or ask for new offsets. Never copy original times blindly. Report untimed matches alongside playable ones.

Use the same ordered reel for voices, recurring sounds and alternative repairs. Offer a short comparison and a longer contextual listen. Each entry retains its label, source range, channel format and candidate or render identity. Fetch a specific range in compact mono or full stereo with `cue listen REF`. When a comparison spans several responses, expose the remaining entries and a continuation. Keep evidence cited by a decision after disposable preview handles expire.

The review replay tested paging, missing transcripts and identical spellings. Whether agents discover these tools unaided remains an open question.

## 8. A worked editorial decision

In *The Sunday Post*, sustained tones from the opening bell appeared around 13,240, 13,650, and 14,100 ms. The intervals were 410 and 450 ms. These landmarks can lag the audible attacks. Check the proposed cut by ear. The brief called for two quick strikes, a pause, then one more. A strong spoken performance made a local repair attractive.

The agent files the scene, source revision, timestamps, expectation, observation, and evidence in a script. It compares a local edit, a revised generation prompt, and accepting the deviation. It recommends preserving the performance and lengthening the second interval. Under delegated discretion the agent can record this remedy before making the repair.

```python
scene = project.scene("01")
issue = scene.add_issue(
    id="signal", audio=scene.take("performance").audio, start_ms=12700, end_ms=15900,
    expected="Two quick strikes, a pause, then one.",
    observed="Three strikes at nearly even intervals.",
)
issue.choose("edit", reason="Preserve the delivery and avoid a retake.")
```

The choice has to be applied before a change that carries it out, so a repair never picks its own remedy.

If the policy leaves the remedy to the producer, `cue attest decision issue:signal edit` records their choice.

### Bind the evidence to the candidate

Assume the current opening edit is the uncut take. Save the script below as `pauses.star`. Run `cue run pauses.star` to hear three options and keep each as a change. Each candidate captures an independent alternative based on the same scene. The host renders its previews from that candidate's frozen mix.

```python
scene = project.scene("01")
base = scene.edit.audio
room = base.clip(33400, 34050)

def compare():
    listen(scene.mix.render().clip(12700, 15900), label="Original")
    for extra in [400, 550, 600]:
        fill = room.clip(0, extra + 40)
        corrected = base.insert(13950, fill, crossfade_ms=20)
        candidate = scene.candidate(
            label="Add %d ms" % extra,
            edit=corrected,
            issue="signal",
        )
        candidate.listen(12700, 15900)

compare()
```

`scene.candidate` freezes the current working changes plus the supplied edit, without installing the alternative in the working copy. `project.candidate(label=...)` captures an entire working copy. Each change lists its full scope. A candidate's audio references are bound to its graph, render settings, and ranges. An unrelated `listen` result cannot be attached by matching labels.

The following response omits repeated metadata for readability.

```json
{
  "project": "post",
  "revision": "r42",
  "audio": [{"label": "Original", "id": "a_0"}],
  "changes": [
    {"id": "change_1", "label": "Add 400 ms", "previews": ["a_1"]},
    {"id": "change_2", "label": "Add 550 ms", "previews": ["a_2"]},
    {"id": "change_3", "label": "Add 600 ms", "previews": ["a_3"]}
  ],
  "impact": {"shared_by_all": {"review": ["scene:01", "program"], "new_requests": 0}}
}
```

Adding 550 ms predicts a second interval of 1,000 ms. The extra 40 ms of room tone pays for two 20 ms overlaps. The longest option needs 640 ms of the available 650 ms. The source timings come from the production. This proposed recipe still needs a listening test for audible seams, room noise, and neighboring speech.

```sh
cue apply change_2 --reason "The longer pause reads clearly and preserves the delivery."
cue next
```

Cue returns a commit receipt and a verification task. The agent listens to the affected range in the committed scene, checks the interval and surrounding words, and records the outcome. A successful check might look like this.

```python
project.issue("signal").verify("pass", start_ms=12700, end_ms=15900, evidence="Third ring follows the pause. Speech remains clear.")
```

A failed check reopens the issue. Later changes to the verified sound or its timing invalidate the verification. A decision to edit, the change that was applied, an agent's verification, and a producer's approval are distinct events.

### Compare the signal across locations

After verifying the repair, the agent can save the selected passage with `project.add_sound("bell", scene.edit.audio.clip(start, end))`. The start and end are verified positions in the corrected performance. Each later placement can have its own treatment.

```python
master = project.program.render()
bell = project.sound("bell")
hits = review.occurrences(master, bell, include_embedded=True)
report([[h.scene.id, h.at_ms, h.method] for h in hits])
listen(review.reel([h.excerpt(tail=True) for h in hits]), label="All locations")
```

The render manifest gives exact positions and tails for scheduled placements. Waveform matching suggests additional copies embedded in performances. The response identifies the source of each hit and suppresses duplicates. The agent listens for masked or coincidental matches.

Offer a short comparison for rhythm and a contextual comparison with adjacent words and decay. Derive both from the current render's timing map. If five locations are expected and four are scheduled, identify the location still needing an embedded-sound check. A missed tone or an echo alone is insufficient evidence of a missing or extra strike. When an earlier scene changes length, regenerate the ranges from the placement IDs and flag any manual windows that still refer to the old render.

## 9. Project management as code

### Four views of production progress

A finished mix can coexist with an unheard passage, a deliberate imperfection and a pending producer decision. Derive these views from artifacts, listening notes and decisions on their actual revisions. Avoid a single project stage that tries to summarize them all.

| View | What a fresh agent needs to know | What changes it |
| --- | --- | --- |
| Production | Which scenes are drafted, recorded or mixed? What is the latest playable delivery, its duration and revision? Is it current or published? | A new recording or render advances production. Changed inputs flag the affected scenes and leave the prior delivery playable. |
| Listening | Which ranges were heard, which lack evidence and which need another listen? | Listener observations cover specific audio. Recheck changed passages and affected transitions. Preserve evidence for unchanged audio. |
| Editorial | Which issues are open, awaiting verification, corrected or accepted as exceptions? | A remedy and its verification establish the outcome. A later decision can supersede it while preserving the earlier rationale. |
| Approval | What has the producer been asked to approve? What was approved, remains pending or has gone stale? | Only an explicit decision grants approval. Show which actions need it and which can proceed. |

For example, two actors may intentionally use different vowels. If a producer later requests consistency, link the new correction to the earlier exception and verify it against the revised audio. The handoff should show one current outcome for that issue. The production replay illustrates how counting historical verifications as fixes inflates the result.

### Inspect and change related scenes

Give every preview and receipt the same compact impact view. Compare the base and proposed revisions by recording request, edited performance, scene mix, and assembled program. For each layer, distinguish changed inputs, reusable artifacts, existing approvals that would lose coverage, and listening still required. A placement can change the program while leaving a dry performance intact. With no prior approvals, the count at risk is zero even when several scenes need review.

Track planned work separately from defects. An intended bell awaiting placement is a production task. An absent bell in a mix that was supposed to include it is a possible defect. Both can generate listening tasks. Let the agent record the distinction so that a later session can tell what went wrong and what simply remained to be done.

A reference audit asks which selected takes used a different generation clip for Iris. The operation returns only exceptions. A listening-only sample never affects this comparison.

```python
def audit(voice):
    if voice.generation_ref == None:
        return report({"voice": voice.id, "status": "no generation clip"})
    affected = []
    for scene in project.scenes:
        for take in scene.selected_takes:
            if take.request == None:
                continue
            used = take.request.voice_refs.get(voice.id)
            if used != None and used != voice.generation_ref.digest:
                affected.append([scene.id, take.id])
    report({"voice": voice.id, "outdated": affected})

audit(project.voice("iris"))
```

Imported recordings without requests and strategies using provider voice IDs need separate checks. A general audit reports those categories as unassessed.

The following bulk edit assumes the scenes have location metadata. It lowers every outdoor bell by 2 dB. It reads staged changes immediately. Only the affected mixes and their downstream reviews should change. Existing take approvals and recording requests remain valid.

```python
def soften_bells():
    for scene in project.scenes:
        if scene.location == None:
            fail("Missing location in " + scene.id)
        if scene.location.exterior:
            for bell in scene.placements("bell"):
                bell.adjust_gain(-2)

soften_bells()
report(project.impact().summary())
```

Run it once, check the impact and apply the change. The batch is atomic across scenes. If a location is unknown, stop and identify the missing metadata before committing.

## 10. State, authority, and recovery

### One recorded version of each fact

| Object | Durable identity and purpose |
| --- | --- |
| Project and brief | Stable ID, source, audience, adaptation approach, sound palette, policy and versioned strategy |
| Voice | Stable speaker ID, direction, optional character notes, listening samples and generation references |
| Scene | Ordered script cues, roles, location, creative direction, selected takes and edit |
| Request and take | Exact model input, provider route, references, original audio, receipt and confirmed cost |
| Sound and placement | Shared dry asset, local timing, gain, treatment and output location |
| Program | Ordered scene revisions, transitions, chapter positions and delivery settings |
| Listening observation | Listener, audio identity, stage, range, time coordinates and optional notes |
| Issue and decision | Evidence, alternatives, recommendation, actor, rationale, revision, outcome and any superseded decision |
| Approval | Target, revision, actor, decision and reason, independent of listening and remedy selection |

### Keep the working copy small

SQLite records the committed production facts and revision history. Store original recordings, reusable sounds and delivered audio as immutable files identified by content digest. Keep versioned text for the brief, scripts, strategies and recipes. A decision can cite an existing asset without duplicating the audio.

A working copy is one invocation's view of a committed revision plus its staged changes. Read unchanged media by reference. Stage only what the script changes. Validate the result and save it as a change. Applying it commits everything together. Another process can reopen the project without the previous conversation or interpreter.

For the first release, let people inspect and edit readable documents through explicit export and a script that reads the edited file. For example, export the brief with `cue export brief bible.md`. After editing, run `cue run --file bible=bible.md -e 'project.brief.replace(files["bible"].text)'`. The export names its revision, so the script fails if the brief has changed since. Editing an exported file alone has no effect on the project. Opening a project never runs its documents as code.

Defer automatic file synchronization, three-way merging and fine-grained conflict tracking. Revisit them if real productions show repeated independent file edits or unrelated work getting blocked. Storage trials support sharing immutable media. They do not require building a document version-control system.

### Four independent checks

| Question | Authority |
| --- | --- |
| Who can choose the remedy? | Editorial policy and the recorded scope of the brief |
| Can this edit be committed? | `cue apply`, which checks the policy and the current project |
| Can Cue purchase a recording? | Applicable spending grant, request identity, and available budget |
| Who accepted the result? | A separate approval record tied to an actor and revision |

**Delegated** is the default for independent work. The agent may choose reversible local corrections. Significant creative changes and additional spending require consultation. **Consultative** requires the producer to choose the remedy. **Autonomous** allows choices within the brief and existing spending authorization. Record an explicit user preference before changing modes.

An agent with delegated discretion may apply a permitted repair without asking. In consultative mode the same change needs the producer's choice first, recorded with `cue attest decision change_2 choose`. Recheck the applicable policy at commit. An ambiguous decision scope becomes a question for the producer. Keep agent-reported human decisions distinguishable from authenticated approvals. A successful render, preview, or verification confers no human approval.

### Transaction and conflict rules

1. **Stage privately.** Start from a consistent snapshot. Validate the proposed state and impact. Finish writing any immutable media before committing references. A failure or cancellation leaves no partial change.
2. **Save what was staged.** Bind each change to its project, base revision, exact inputs, script, auditioned ranges and impact. Give it an ID and an expiration. The production is untouched.
3. **Check for conflicts.** Record what the script read and what it changed. At `cue apply`, refuse if any of that has changed since, if a relevant decision has been added or if the policy no longer permits the edit. Unrelated work, such as a recording that arrives for another scene, doesn't block it. Explain a conflict in terms of the objects involved.
4. **Commit once.** Write all edits, decisions, actor, reason and receipt in one SQLite transaction. Preserve enough history to restore an earlier version through a new change. Applying one alternative retires the others from the same run.
5. **Repeat safely.** Applying a change again returns its original receipt, even if later work has replaced it.

Conflict detection protects the write. Approval and listening coverage follow the actual impact. A change to one placement can force a new preview while leaving every original performance approved. Retain evidence cited by decisions and saved changes. Disposable scratch data and expired handles can be reclaimed.

### Generation and external recordings

Use the production's chosen cloud strategy for drafts and final takes, subject to the same budget and authorizations. Keep local review, editing and rendering available without provider access. Accept imported recordings and reusable sound clips with accurate provenance. Never attribute external work to a cloud provider by default.

Defer installing and dispatching local models through Cue. The local sound test found useful individual sounds, with considerable manual work to meet timing and performance directions. Revisit a local provider if repeated productions justify the installation, model management and authorization work. Keep spending permission, editorial decisions and human approval separate.

### Remote work

Scripts prepare orders. `cue grant` records permission to spend on one. A trusted channel that authenticates the producer is deferred, so a grant is the agent's report of the producer's decision, and the enforceable limit is a spending cap set at the provider. A grant specifies scope, permitted provider and attachments, amount, and expiry. Submission checks the frozen request, current authority, cache, and available funds. Persist the request identity and reservation before sending. A second process cannot spend the same balance or resubmit an outstanding job.

An ambiguous timeout retains the hold and requires reconciliation. `cue sync` retries safe status and billing reads and recovers a saved response without being asked. A local budget controls submissions. The final provider charge can exceed a reservation. Expose estimates, outstanding holds, confirmed charges, and overruns separately. Committing a local edit never triggers paid regeneration.

### Failures should point to a useful next action

```json
{
  "error": {
    "code": "STALE_CHANGE",
    "subject": "change_2",
    "changed": ["scene:01"],
    "message": "The scene changed after the audition.",
    "hint": "Run the script again against its current edit."
  }
}
```

Script errors include the call site, symbol, and expected units. Media failures identify the asset and range. Permission failures identify the missing capability. Omit credentials and embedded reference audio from diagnostics.

## 11. Host architecture

```text
                 Agent or human operator
                       /          \
             Starlark scripts    Effect commands
                       \          /
              Typed operations and capabilities
                            |
            Snapshot, validation and impact analysis
                  /         |           \
          Audio graph   Project ledger   Provider jobs
             |              |                  |
         Render cache   SQLite + files    Cloud adapters
```

**The production API is independent of the interpreter.** Go domain types express snapshots, edits, timing, impact, and receipts. Adapters convert their arguments and results at the boundary. No Starlark values, command-line parsing, or subprocess calls belong in the production API. An additional client can reuse the same behavior without embedding a shell.

### Modules

Each part that works without a project is a module with its own evals, so its rules are tested directly and not through whole commands.

| Module | Responsibility | Depends on |
| --- | --- | --- |
| `cue` | Commands, script API, project state, authority and money | All others |
| `script` | Runs a script within limits, with only the operations it is given | |
| `mix` | Audio values, cuts, treatments, mixes, mastering and analysis, decoded only where they are read | `audio` |
| `requests` | Turns a scene, a cast and a strategy into exact, priced recording requests | `providers` |
| `providers` | Exchanges with recording services | |
| `audio` | Resampling, loudness and peak limiting | |
| `store` | Files that are written once and checked by digest | |

### Libraries and recipes

A library exports reusable functions. A recipe is a runnable workflow with a declared input schema. Both declare an API version. Discover them through `cue help recipes`. Use `cue help @project/review-bells` to inspect a recipe's source, requirements, and pinned dependencies before invoking it.

```text
lib/
    acoustics.star
recipes/
    review-bells.star
```

For example, the production can preserve a characteristic shop-window sound in `lib/acoustics.star`.

```python
def through_glass(clip):
    return clip.lowpass(1500).gain(-4).pan(-0.35)
```

A recipe in `recipes/review-bells.star` imports the function and compares two versions.

```python
load("project:lib/acoustics.star", "through_glass")

dry = project.sound(args["sound"]).audio
listen(review.reel([dry, through_glass(dry)]), label="Dry / behind glass")
```

Run it with `cue run @project/review-bells --arg sound=bell`. The host validates arguments as data. Built-in, strategy, and project names have separate namespaces. A script registers a recipe with `project.add_recipe("review-bells", files["recipe"].text)`. The recipe registry records source digests, parameter schemas, and API requirements. A named run uses the committed version. An explicit script path runs the supplied file. Record the exact script and imported dependency digests in the receipt. Detect incompatible versions before execution.

### Access and resource limits

| Origin | Execution rule |
| --- | --- |
| Agent-supplied file or stdin | Execute only on explicit invocation by the caller. |
| Built-in recipe | May implement a documented shortcut. Follow identical domain checks. |
| Project or third-party strategy | Inspect as data by default. Require explicit invocation or an authorized, version-pinned import. |

A script can only read the project, compute and save a change, so recipes and libraries need no permissions of their own. Everything that needs authority is a command that the agent runs separately. Disallow module initialization that changes the working copy or emits output.

Keep provider credentials, direct database access, filesystem reads other than the named files, process execution, and network sockets outside the interpreter. Bound interpreter steps, argument sizes, graph size, decoded frames, memory, scratch space, output media, and elapsed time. Host operations consume these budgets even when a single expression invokes them. Support cancellation between audio blocks. Run untrusted code only with isolation and enforceable hard limits. If unavailable, decline untrusted execution while retaining inspection.

### What must be true and what can evolve

| Required behavior | Simple first implementation | Optimization if measurements warrant it |
| --- | --- | --- |
| Immutable audio with repeatable results | Lazy evaluation, range rendering, and bounded caches shared across runs | Finer cache reuse and parallel rendering |
| Private staged changes | Shared immutable media, a private set of edits, and an atomic validated commit | Incremental impact calculation and finer conflict detection |
| Stale changes cannot overwrite new work | Track what each script reads and changes, including collection membership | Merge edits to different parts of one object |
| Auditioned choice stays identifiable | Retain candidate media, input identities, and edit operations | Deduplicate graph nodes and cached intermediates |
| Consistent help and bindings | Small typed registry with tested examples | Generate reference pages and richer introspection |

A partial render must remain equivalent to the same range of a full render. A production of 14 short scenes was already too long to audition or save when every script decoded whole programs, so ranges are part of the first implementation. A graph is an internal description of inputs and operations. An agent never has to construct it manually. Test repeated auditions across working copies with a cold render as the control.

## 12. Implementation sequence

Start with a small working production and expand only where the next editorial decision requires it. Treat the full command and API lists as a target. For each milestone, implement only the operations its production test requires.

1. **Make one scene reviewable.** Start from a source, record the brief and voice choices, write an addressable script and import a performance. Reopen from a nested directory, hear the scene and explain the next decision using embedded guidance alone.
2. **Complete a correction.** Find a problem by ear, choose a remedy under policy, compare three independent previews and apply one exact choice. Also test an interrupted review, a failed script and a stale change. Verify that original recordings remain available and that playback grants no approval.
3. **Carry the work across scenes.** Compare recurring words and sounds, reuse a treatment, assemble a program and export a playable delivery. Hand the project to another session. It must recover what was heard, which decisions still apply, what remains unapproved and which recordings can be reused after an edit.
4. **Connect authorized generation.** Add cloud estimates, optional audition quotes, grants, submission and reconciliation. Exercise interrupted work and competing reservations with simulated requests before using a live provider. Complete a production from fresh material and verify spending and delivery independently.

**Release test.** Can a fresh agent discover a problem, construct a useful experiment, preserve a good performance and leave another agent enough evidence to continue? Use the production test to identify obstacles. Use the controlled comparison for claims about efficiency.

## 13. Replacing the current interface

The current release has 68 commands and a script API with several styles. Both are replaced together. The production engine, audio code, store and provider adapters stay.

- Build the new interface on one branch and merge it whole, so `main` never offers two interfaces.
- Delete the old commands, script names, JSON plan formats and their tests. Keep no aliases, conversions or hints for the old names.
- Clear the old interface away first, then build on the engine that is left. Nothing new has to work next to the old commands.
- Projects made with earlier releases don't open. Finish them with the release that made them.
- Carry over each requirement about production behavior, such as money, authority, audio accuracy and recovery. Drop those that only describe the old surface.

This table accounts for every current command. Remove it when the replacement is complete.

| Today | Replacement |
| --- | --- |
| `next`, `context` | `cue next [REF]` |
| `help`, `api`, `version` | `cue help`, `cue --version` |
| `status`, `show`, `history`, `issues`, `jobs`, `proposals`, `sounds`, `strategies`, `terms` lookup | `cue eval` |
| `eval`, `run`, `apply` | `cue eval`, `cue run`, `cue apply` |
| `run --save` | `cue init PATH --from PROJECT` |
| `init`, `answer`, `setup`, `import`, `register`, `sound`, `add-scene`, `retire`, `restore`, `terms` edits, `mark`, `takes`, `issue`, `verify`, `reference`, `cast-reference`, `publish` | `cue init` for the project. Everything else is a script with `--file` where needed. |
| `decide` | `project.decide` for the agent, `cue attest decision` for the producer |
| `probe`, `analyze`, `windows`, `reel`, `treat`, `compare`, `audition`, `mix-check`, `suggest`, `impact`, `check --lines`, `render --lines` | `review`, `audio` and `project` functions in `cue eval` or `cue run`, and built-in recipes |
| `listen`, `review` | `cue listen`, `cue attest heard` |
| `check`, `render`, `program`, `master` | `cue check`, `cue render` |
| `cast`, `test-line`, `plan`, `prompts`, `estimate` | `production` functions that return prompts, estimates and orders |
| `budget`, `grant`, `submit` | `cue budget`, `cue grant`, `cue submit` |
| `poll`, `sync-cost`, `recover`, `prices` | `cue sync` |
| `charge` | `cue attest charge` |
| `export`, `compile` | `cue export` |
| `storage`, `cache` | `cue storage` |
| `mcp` | `cue mcp` |
