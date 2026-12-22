# Cue · A CLI with a code interface

**Design proposal** · Greenfield audio production system · For product designers, agent developers and implementers

## The decision

Build one portable executable with two ways to use the same production engine. A short command answers a familiar question or carries out a specific decision. A Starlark program combines operations, keeps intermediate results local and returns just the evidence the agent needs. An agent can switch between the two at any step.

**The unit of interaction is a decision.** If an agent needs to hear three versions of a repair before choosing one, Cue should be able to prepare all three in one invocation. The agent listens, makes or requests the decision, then applies the exact version it heard.

**The first release should help an agent make a better drama with less producer intervention.** Start with one complete path from source to a listenable scene. Let the agent find a problem, hear alternatives, keep a strong performance and hand off the result. Add infrastructure when a production exposes a concrete obstacle.

Each script stages its work privately. Preview is the default. The caller can authorize a direct local edit or save selected alternatives for a later choice. Neither action buys a recording or grants creative approval.

This is a greenfield proposal. Commands and examples describe the intended product. Python highlighting is used for Starlark. [Cue research](cue-research.md) collects the prototype trials, measurements, listening samples and open questions. The [interface comparison](cue-research.md#what-the-sunday-post-trial-established) supports composition and compact output. Model token savings remain unproven.

**Reading paths**

- For the agent experience, start with [commands](#3-the-command-surface), [working copies](#4-working-with-code) and [the bell repair](#8-a-worked-editorial-decision).
- For the production workflow, follow [authoring and casting](#5-from-source-to-a-recorded-scene), [editing and delivery](#6-editing-timing-and-delivery) and [listening](#7-listening-and-review).
- For implementation decisions, see [production state](#9-project-management-as-code), [authority and recovery](#10-state-authority-and-recovery), [host architecture](#11-host-architecture) and [release priorities](#12-implementation-sequence).

### What the first minute feels like

```sh
cue next
cue eval '[s.id for s in project.scenes if s.stale]'
cue api audio
cue api Audio.insert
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

The host can reuse decoded audio across the edits and return three labeled previews. The script handles no temporary filenames, sample arrays, or intermediate edit documents. Add an input schema to save the code as a recipe. Later sections show how to turn those previews into selectable changes.

## 1. Product contract

Cue's primary user is an agent working with a producer. The producer supplies creative intent and sets boundaries. The agent interprets material, directs performances, listens and exercises judgment. Cue manages production facts, executes operations, enforces constraints and preserves evidence across sessions.

The general pattern applies to domains beyond audio. Give the agent a few stable entry points, typed objects it can compose, a way to select what comes back and an explicit boundary for lasting effects. Audio is a useful test because the objects are large, quality depends on listening, and some actions cost money.

| Design goal | Observable behavior |
| --- | --- |
| Economical interaction | A query across 100 scenes can return two exceptions. The other 98 scenes stay out of the conversation. |
| Expressiveness | An agent can invent an audition, a continuity check or a batch transformation without adding a command. |
| Discoverability | A new agent can start with `cue next` and learn just the operations needed for its current task. |
| Continuity | A fresh session can explain what changed, why it changed, what was heard and what still needs a decision. |
| Trust | Either interface produces the same checks, costs, revisions and invalidation rules for equivalent work. |
| Portability | The Go executable includes the interpreter, local audio tools, storage, help and built-in recipes. Local work needs no daemon or external scripting runtime. |

The initial product excludes a graphical editor, arbitrary native extensions, an interactive interpreter session and general-purpose shell access inside scripts. Provider access is optional. A local project can be inspected, edited, reviewed and rendered offline.

## 2. Decide where an operation belongs

| When the agent wants to… | Preferred surface | Example |
| --- | --- | --- |
| Orient itself or resume work | Command | `cue next` |
| Inspect one known object | Command | `cue show scene:01` |
| Answer an ad hoc question | Read-only expression | `cue eval 'project.scene("01").duration_ms'` |
| Commit a known, authorized local edit | Transactional script | `cue run --apply repair.star` |
| Compare, filter, branch, iterate or transform | Script | Find every scene using an outdated narrator reference |
| Repeat a technique with new inputs | Named recipe | `cue run @builtin/review-joins --arg scene=01` |
| Save alternatives for another listening turn | Script with explicit persistence | `cue run --propose options.star` |
| Choose a previously computed result | Command with an immutable identifier | `cue apply p_8hf2` |
| Order a recording | Explicit action with independent authority checks | `cue submit q_19cs --grant g_6k` |

**Rule for adding a command.** A command earns a name when it is a frequent starting point, a common one-step outcome or a consequential boundary. A reusable technique begins as a recipe. An operation that needs access to samples, persistent state or provider credentials belongs in the host. The design avoids maintaining a separate command for every method in the scripting API.

For example, `cue status` is worth learning. An operation to compare every outdoor bell with its indoor counterpart at three gain settings belongs in a script. A team that uses that comparison often can publish a named recipe with its own help.

### Why host a language?

Shell pipelines already handle batching and filtering well. They remain a good choice when a command produces all the data needed for the next operation. Hosting becomes valuable when intermediate values are expensive to serialize, multiple operations need a consistent view of state, or a result needs to carry its provenance into a later decision. One Starlark invocation can keep an audio graph, exact timing and a project snapshot together.

The cost is a second syntax to learn, an interpreter to constrain and a public programming API to maintain. Choose a small Starlark dialect with functions, comprehensions, loops and explicit host objects. Give the language no ambient access to the operating system. Keep the same help and error vocabulary across both surfaces. If a routine task requires boilerplate to start a script, the product is missing a shortcut.

**What counts toward token efficiency?** Charge the whole interaction, including discovery, program text, errors, intermediate results and follow-up questions. Measure what reaches the model after any local filtering. A short command and a script should both be able to request the same compact view of a familiar object. Prefer a script when the agent needs to define a new view, combine objects, or reuse a calculation. Audio that the agent must actually hear still consumes listening capacity.

## 3. The command surface

```text
cue init PATH                     Create a project and start intake
cue next                          Show the next decision and relevant context
cue status [TARGET]               Show delivery, review, decisions, approvals and cost
cue show REF                      Inspect a project object, artifact or proposal
cue history [TARGET]              Explain changes and decisions
cue help [TOPIC]                  Learn a workflow
cue api [SYMBOL]                  Discover script objects, methods and examples
cue eval EXPR                     Return one read-only expression as JSON
cue run [MODE] FILE|-|@RECIPE     Preview by default. Choose --apply or --propose
cue import KIND PATH --id ID      Ingest a source, document or media asset
cue estimate --script             Forecast gross cost before casting
cue estimate SCENE                Show reuse, costs and optional pronunciation checks
cue probe FILE                    Inspect a media file without a project
cue listen REF                    Fetch a specific audio preview
cue review REF                    Page through a recording or report a heard range
cue compare --term TERM           Find and compare a word or phrase across voices
cue apply PROPOSAL                Commit a validated local change
cue issue SCENE FILE              Record a defect, evidence and alternatives
cue decide TARGET ...             Record a choice and its rationale
cue verify ISSUE ...              Record the outcome against a revision
cue submit QUOTE --grant GRANT    Order exactly the authorized remote work
cue render [TARGET]               Compute a local artifact and return its ID
cue export REF PATH               Write a copy to an explicit destination
cue publish REF                   Register a delivery in the project history
```

Flags such as `--project PATH`, `--format json` and `--limit N` have the same meaning across commands. Use explicit filesystem paths for initialization, imports and exports. The list shows the main operations. Workflow help supplies the detailed forms and examples. A growing project should primarily acquire new recipes and domain objects.

### Project discovery

Both surfaces use a single resolver before opening state.

1. An explicit `--project PATH` names the exact root. Fail if invalid, even if the working directory belongs to another project.
2. Otherwise, walk from the physical working directory toward the filesystem root. Select the nearest `.cue/project.json` marker. A nested production wins. Stop with a diagnostic if a marker is malformed or unreadable.
3. Create the marker at initialization, before the first onboarding answer. An interrupted interview is a discoverable project.
4. Outside a project, keep general help, API lookup, initialization and standalone media inspection available. For project operations report `NO_PROJECT` with an example of `--project`. Never initialize implicitly.

Shell paths for a script, import or export resolve against the caller's working directory. References inside a script resolve through the selected project's catalog. A script's location never changes its target. Results identify the selected project and revision so an agent can catch a mistaken working directory.

Resolve the root once per invocation. Keep object IDs independent of directory names. Creating a folder called `01` must leave the meaning of `cue show scene:01` unchanged. If an inner project is still in intake, offer its next question and keep the enclosing production out of scope. Test these rules with the same operation from the root, a nested folder, and a different project with an explicit override.

```sh
cue --project ./post run ./post/recipes/check.star
cd post/recipes
cue status
cue run - <<'STAR'
report(project.title)
STAR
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
  "learn": ["cue api Audio.insert", "cue help review"]
}
```

Prioritize work the agent can safely continue. Surface required producer decisions when they block the requested action. An outstanding approval for an earlier scene should remain visible without hiding a finished mix or an authorized correction. `cue status` expands the [four dimensions of progress](#four-views-of-production-progress).

Help teaches process. API lookup teaches syntax. A single registry describes each operation's signature, units, effects, return type, error codes and a short runnable example. The registry supplies both the Starlark bindings and reference documentation. `cue api` initially lists only namespaces. `cue api Audio.insert` explains one method. `--format json` supports agents that generate or validate scripts programmatically.

Include valid ranges, defaults, timing coordinates, and mutually exclusive options in symbol help. Distinguish a pause before a cut from the gap between scenes. Validate each operation as soon as its arguments are known, before decoding or rendering unrelated audio. A bad reflection delay should identify the placement, supplied value, and allowed range in the first diagnostic. Test examples at the documented boundaries.

During intake, the same mechanism asks one meaningful question at a time. Store the source, audience, fidelity to the text, speaker intentions and sound palette as they become known. Present integrated and layered approaches in terms of creative consequences before asking the producer to choose. In an integrated production the model performs a complete scene. In a layered production, dialogue, effects, and ambient sound can be replaced and mixed independently. The chosen strategy contributes stage-specific instructions. A separate request builder turns the agreed script and direction into a model prompt.

## 4. Working with code

The Go host embeds Starlark. Each invocation starts with a clean interpreter, an identified project revision, and explicit capabilities. File and stdin execution have the same semantics. Use functions for loops and branches. Across runs, agents share project state, saved recipes, and artifact IDs. Interpreter variables disappear.

### Choose how the work ends

| Invocation | Behavior on success |
| --- | --- |
| `cue eval EXPR` | Evaluate one expression in a read-only environment and report the value. |
| `cue run FILE` | Preview. Return the requested evidence and compact impact summary, then discard staged changes. |
| `cue run --propose FILE` | Save only the alternatives nominated by the script, with their evidence. Leave the active edit unchanged. |
| `cue run --apply FILE` | Commit the explicitly staged, permitted changes in one transaction. Return a receipt. |
| `cue apply ID` | Recheck the caller's authority and apply one saved plan by ID without rerunning the script. |

**The script nominates. The caller controls persistence.** `candidate.propose()` nominates an alternative. In a plain preview it can return a labeled audition, but it creates no durable proposal or applicable ID. With `--propose`, publish all nominated plans together only after the script succeeds. Reject an empty nomination set, conflicting mode flags or a nomination during direct apply. A recipe cannot change its own mode.

**Listening leaves the edit alone.** Constructing or auditioning alternatives never selects one. An apply run that only listens commits no content changes. An agent can stage a known repair directly. When the choice requires another listening turn, save the options with `--propose` and use `cue apply ID` for the exact choice. Rerunning code starts a fresh evaluation against current inputs.

Temporary audio, result pages and offline quotes may survive cleanup until their stated expiration. They provide inspection or a separately authorized next action. They cannot stand in for a saved proposal, change the active production or establish that anybody listened.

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

### Small vocabulary, predictable output

| Entry point | Principal values and operations |
| --- | --- |
| `project` | Brief, sources, speakers, scenes, assets, program, revisions, issues, and impact |
| `audio` and `Audio` | Clip, insert, concatenate, crossfade, envelope, filters, reflections, pan, and mix |
| `analysis` | Peaks, quiet regions, pitches, attacks, and similarity candidates |
| `review` | Listening windows, joins, comparisons, occurrences, and reels |
| `production` | Compile, inspect dependencies, estimate, check reuse, and prepare a quote |
| `report`, `listen`, `candidate.propose` | Return selected data, present media or nominate an alternative under the caller’s mode |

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

Only requested values and a small execution summary reach stdout. Results exclude sample arrays, embedded references, full scripts, and model prompts unless explicitly requested through appropriate operations. `listen` returns a handle, label, range, duration, and source identity. An audio-capable transport can attach media. A text client can fetch a handle with `cue listen`.

Cue limits text and media separately. Return omitted counts and a snapshot-bound continuation retrievable through `cue show page_3`. Expiration requires rerunning the query. Errors return a structured diagnostic and a nonzero exit status. Human-readable progress goes to stderr.

Size the whole encoded response against the receiving transport's byte limit, including metadata and encoding overhead. If the budget is unknown or audio would overflow it, return labeled handles with expiration times. The [listening contract](#7-listening-and-review) applies to both commands and scripts.

## 5. From source to a recorded scene

### Create the production

```sh
cue init post
cd post
cue import source ../story.txt --id story
cue next
```

The agent conducts intake with the producer, then saves known answers incrementally. This example runs once with `cue run --apply opening.star`. The project remains resumable if some choices are open.

```python
project.brief.update(
    title="The Sunday Post",
    treatment="Faithful radio adaptation",
    audience="Adults",
    sound="Unscored. Two quick strikes, a pause, then one.",
)
project.set_strategy("integrated@1")
iris = project.add_voice("iris", name="Iris", direction="Warm, dry Yorkshire delivery.")
scene = project.add_scene("01", title="Sorting Office", source=project.source("story"))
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

1. **Find the uses.** Show every matching scene, cue, speaker and surrounding phrase. Include known aliases and inflections. Let the agent distinguish different meanings or intentional variants before changing a global reading.
2. **Offer a check at estimate time.** For a new term or speaker, surface relevant casting samples, prior checks and recorded performances. Distinguish available audio from a listener’s observations. If another sample would help, quote a short contextual excerpt in the selected voice. Show the actual prompt and separate price. Keep optional tests out of the scene total. The agent can proceed without buying a test.
3. **Compare the performances.** Once another speaker records the term, offer a [labeled comparison](#compare-performances). A shared prompt or transcript spelling gives no assurance that the vowels agree. Check the edited result when the words change.
4. **Keep the decision in context.** Record the intended reading, any accepted exception, who chose it and which performances it covers. A later correction can supersede that exception. Show the affected lines and smallest replacement jobs before requesting a retake. An integrated recording may require a whole new scene. Prefer a reversible repair when it preserves the performance and survives listening.

The [production trial](cue-research.md#the-end-of-the-story) exposed both a proper name and a lowercase word. Repeat this check as new dialogue arrives, without requiring a project-wide audition before production can start.

### Cast and record

First, offer a script-wide estimate while the cast is still being developed. Price the directed lines, spoken spellings and scripted sound jobs before attaching references. List missing cast inputs, unknown rates and blocked scenes. A partial subtotal must be marked incomplete. Separate the first pass before reuse from optional auditions, pronunciation checks and replacements. The forecast cannot authorize a request. The [Tower replay](cue-research.md#later-productions) tested this distinction.

An audition, a performance, and an isolated effect follow the same request lifecycle. The agent first inspects a draft with strategy-specific guidance. `cue estimate SCENE` and the corresponding script operation use the same compiled requests and evidence. Compiling a request freezes the prompt, model, routing, and permitted attachment identities. Preparing a quote makes no provider call.

```python
iris = project.voice("iris")
line = project.scene("01").line("iris-01")
request = production.audition(iris, line)
report(request.summary())
report(production.quote(request).summary())
```

A quote summary includes a retrievable ID, expiration, reuse status, estimate, uncertainty and suggested reservation. Only a quote whose inputs still match the committed project is eligible for submission. A quote based on uncommitted changes is an estimate until the agent commits and refreshes it. A changed prompt or attachment requires a new quote. With independent spending authority, the agent can order and inspect the result.

```sh
cue submit q_19cs --grant g_6k
cue status job:j_28
cue listen take:t_12
```

After listening and obtaining permission to use a clip for generation, the agent assigns the selected reference in an authorized transaction.

```python
iris = project.voice("iris")
iris.set_reference(project.take("t_12"), purpose="generation")
report(project.impact().summary())
```

A listening-only reference never enters a model request. Compile the scene from the committed script and voice references. `production.compile(scene)` returns one or more requests according to the strategy. Inspect and quote each missing request. Previously verified recordings with matching inputs remain reusable. A returned take has a stable ID. Use `scene.select_take("performance", project.take("t_43"))` to select it after review. Layered strategies expose role IDs for dialogue, individual effects, and ambient tracks.

For offline work, `cue import audio take.wav --id local-01` registers an external recording with local provenance. The agent can select that recording without a provider receipt. Cue must distinguish an imported recording from a verified response to a particular request.

## 6. Editing, timing, and delivery

### Pick the right stage

| Value | Meaning |
| --- | --- |
| `scene.take("performance").audio` | Immutable selected recording in its original time coordinates |
| `scene.edit.audio` | The corrected performance after source edits. In a layered scene, address each track's edit explicitly. |
| `scene.mix.render()` | Scene timeline including placements, envelopes, and treatments |
| `project.program.render()` | Assembled scenes with transitions and chapter positions |
| `project.program.master(profile)` | Delivery processing with explicit loudness, peak, and format settings |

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
| `at_ms=15480, anchor="timeline"` | Absolute scene time | Remains at 15,480 ms |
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
| `render()` or `cue render` | Compute an immutable audio value, optionally cached. The command returns an artifact ID. |
| `listen()` or `cue listen` | Present or fetch a labeled excerpt for review. Playback conveys no approval. |
| `cue export REF PATH` | Write a copy to a caller-selected path. Refuse accidental overwrite. |
| `cue publish REF` | Record an official local delivery after checking the revision, open issues, and required approvals. No external upload occurs. |

Scripts may compute and audition values. Export and publication are separate explicit actions, even in apply mode. A preview of a draft must be traceable to a committed revision before publication.

## 7. Listening and review

An agent needs to answer three questions by ear. Has it heard enough of the production? What went wrong at a particular moment? Which performance or repair works best? Use the same review tools for a take, an edited scene, a candidate and a delivered program. Keep the stage and time coordinates visible.

### Cover a recording

```sh
cue review take:t_43 --page 1
cue review take:t_43 --heard 0 10800 --note "Opening line is clear."
```

Resolve the matched audio directly. Prepare overlapping pages once per audio identity and review settings. Return a compact page with the source revision, actual interval, relevant cue IDs, audio handle and next-page instruction. Reuse prepared audio across processes. Page numbers are navigation aids. Store any reported interval against the exact recording and its time coordinates.

The second command records a listener’s explicit observation. Use it only after hearing the indicated range. An agent may cover several pages before recording a note. Resume from reported intervals, merging overlaps without counting them twice. If the listener supplied no evidence, show coverage as unknown. A playback request, successful transfer or truncated response cannot mark a range heard. No per-page acknowledgment or persistent playback cursor is required.

### Investigate a moment

Start with a cue, a waveform feature, a transcript difference or a listener's timestamp. Play the passage with surrounding words and room decay. Let the agent extend or trim it without repeating the full edit. Preserve the scene, source identity, original and edited ranges where known, expected result and listener observation. An estimate remains a hint until checked by ear.

If the listener identifies a defect, pause for a remedy decision under the editorial policy. Compare a reversible edit, regeneration with revised direction and acceptance where appropriate. Weigh quality, continuity, cost and the risk of losing a good performance. After the change, replay the committed passage in context and record the outcome separately from approval.

### Compare performances

Offer a short path from a scene to its verified original recordings, matched raw take and active edit. Let the director label an immutable choice with a reason, preserve its current script, and compare the same phrase at different times in different performances. A name should still replay a choice after another edit. Switching the live scene requires separate intent and revalidation of cast, request, audio and edit dependencies. Historical audio with no recoverable script remains available to hear. The [three-reading trial](cue-research.md#later-productions) provides a regression case.

```sh
cue compare --term Nycea
cue compare --term lamia --delivery --at 15:h6:30100:37580 --at 16:c5:25400:28900
```

Find the dialogue even without a transcript. Label each match with its speaker, scene, cue, neighboring lines, audio identity, stage and timing source. Offer estimated ranges when available. The second example supplies scene-local milliseconds for two cues in the current delivery. After a cut, use a verified time map or ask for new offsets. Never copy original times blindly. Report untimed matches alongside playable ones.

Use the same ordered reel for voices, recurring sounds and alternative repairs. Offer a short comparison and a longer contextual listen. Each entry retains its label, source range, channel format and candidate or render identity. Fetch a specific range in compact mono or full stereo with `cue listen REF`. When a comparison spans several responses, expose the remaining entries and a continuation. Keep evidence cited by a decision after disposable preview handles expire.

The [review replay](cue-research.md#review-and-handoff-replay) tested paging, missing transcripts and identical spellings. Whether agents discover these tools unaided remains an open question.

## 8. A worked editorial decision

In *The Sunday Post*, sustained tones from the opening bell appeared around 13,240, 13,650, and 14,100 ms. The intervals were 410 and 450 ms. These landmarks can lag the audible attacks. Check the proposed cut by ear. The brief called for two quick strikes, a pause, then one more. A strong spoken performance made a local repair attractive.

The agent files the scene, source revision, timestamps, expectation, observation, and evidence with `cue issue 01 signal.json`. It compares a local edit, a revised generation prompt, and accepting the deviation. It recommends preserving the performance and lengthening the second interval. Under delegated discretion the agent can record this remedy before making the repair.

```sh
cue decide issue:signal edit --revision i_1 --reason "Preserve the delivery and avoid a retake."
```

### Bind the evidence to the candidate

Assume the current opening edit is the uncut take. Save the script below as `pauses.star`. Run `cue run --propose pauses.star` to keep three options for a later decision. Each candidate captures an independent alternative based on the same scene. The host renders its previews from that candidate's frozen mix.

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
        candidate.propose()

compare()
```

`scene.candidate` freezes the current working changes plus the supplied edit, without installing the alternative in the working copy. `project.candidate(label=...)` captures an entire working copy for a batch proposal. Each proposal lists its full scope. A candidate's audio references are bound to its graph, render settings, and ranges. An unrelated `listen` result cannot be attached by matching labels.

The following `--propose` response omits repeated metadata for readability. Running `cue run pauses.star` would return temporary listening handles without saving any candidates.

```json
{
  "project": "post",
  "revision": "r42",
  "audio": [{"label": "Original", "id": "a_0"}],
  "candidates": [
    {"id": "p_1", "label": "Add 400 ms", "previews": ["a_1"]},
    {"id": "p_2", "label": "Add 550 ms", "previews": ["a_2"]},
    {"id": "p_3", "label": "Add 600 ms", "previews": ["a_3"]}
  ],
  "impact": {"shared_by_all": {"review": ["scene:01", "program"], "new_requests": 0}}
}
```

Adding 550 ms predicts a second interval of 1,000 ms. The extra 40 ms of room tone pays for two 20 ms overlaps. The longest option needs 640 ms of the available 650 ms. The source timings come from the production. This proposed recipe still needs a listening test for audible seams, room noise, and neighboring speech.

```sh
cue show p_2
cue apply p_2 --reason "The longer pause reads clearly and preserves the delivery."
cue next
```

Cue returns a commit receipt and a verification task. The agent listens to the affected range in the committed scene, checks the interval and surrounding words, and records the outcome. A successful check might look like this.

```sh
cue verify issue:signal --revision r43 --clip a_9 --result pass --evidence "Third ring follows the pause. Speech remains clear."
```

A failed check reopens the issue. Later changes to the verified sound or its timing invalidate the verification. A decision to edit, a proposal selection, an agent's verification, and a producer's approval are distinct events.

### Compare the signal across locations

After verifying the repair, the agent can save the selected passage with `project.add_sound("bell", scene.edit.audio.clip(start, end))` in an authorized transaction. The start and end are verified positions in the corrected performance. Each later placement can have its own treatment.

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

For example, two actors may intentionally use different vowels. If a producer later requests consistency, link the new correction to the earlier exception and verify it against the revised audio. The handoff should show one current outcome for that issue. The [production replay](cue-research.md#review-and-handoff-replay) illustrates how counting historical verifications as fixes inflates the result.

### Inspect and change related scenes

Give commands and scripts the same compact impact view. Compare the base and proposed revisions by recording request, edited performance, scene mix, and assembled program. For each layer, distinguish changed inputs, reusable artifacts, existing approvals that would lose coverage, and listening still required. A placement can change the program while leaving a dry performance intact. With no prior approvals, the count at risk is zero even when several scenes need review.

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

Use `cue run --apply soften.star` for an authorized routine edit. For deferred choice, append `project.candidate(label="Outdoor bells").propose()` and run `cue run --propose soften.star`. Applying the batch is atomic across scenes. If a location is unknown, stop and identify the missing metadata before committing.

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

A producer can approve a specific exported program without endorsing every source performance. Bind that decision to the delivered revision and media identities. Leave individual component decisions as they were. Keep a later revision's status distinct from that historical approval.

### Keep the working copy small

SQLite records the committed production facts and revision history. Store original recordings, reusable sounds and delivered audio as immutable files identified by content digest. Keep versioned text for the brief, scripts, strategies and recipes. A decision can cite an existing asset without duplicating the audio.

A working copy is one invocation's view of a committed revision plus its staged changes. Read unchanged media by reference. Stage only what the script changes. Validate the proposed result, then commit the permitted changes together or discard them. Another process can reopen the project without the previous conversation or interpreter.

For the first release, let people inspect and edit readable documents through explicit export and import. For example, export the brief with `cue export brief bible.md`. After editing, run `cue import document bible.md --id brief --base r42` using the revision from the export. If that revision has changed, show the conflict and let the agent inspect the current version before trying again. Editing an exported file alone has no effect on the project. Opening a project never runs its documents as code.

Defer automatic file synchronization, three-way merging and fine-grained conflict tracking. Revisit them if real productions show repeated independent file edits or unrelated work getting blocked. [Storage trials](cue-research.md#shared-audio-across-revisions) support sharing immutable media. They do not require building a document version-control system.

### Four independent checks

| Question | Authority |
| --- | --- |
| Who can choose the remedy? | Editorial policy and the recorded scope of the brief |
| Can this invocation persist the edit? | Host capability and execution mode |
| Can Cue purchase a recording? | Applicable spending grant, request identity, and available budget |
| Who accepted the result? | A separate approval record tied to an actor and revision |

**Delegated** is the default for independent work. The agent may choose reversible local corrections. Significant creative changes and additional spending require consultation. **Consultative** requires the producer to choose the remedy. **Autonomous** allows choices within the brief and existing spending authorization. Record an explicit user preference before changing modes.

An agent with delegated discretion and local commit capability may run `cue run --apply repair.star` without an extra approval step for a permitted repair. In consultative mode the same commit requires the recorded producer choice. Recheck the applicable policy at commit. An ambiguous decision scope becomes a question for the producer. Keep agent-reported human decisions distinguishable from authenticated approvals. A successful render, preview, or verification confers no human approval.

### Transaction and conflict rules

1. **Stage privately.** Start from a consistent snapshot. Validate the proposed state and impact. Finish writing any immutable media before committing references. A failure or cancellation leaves no partial project change or proposal set.
2. **Check for conflicts.** Initially compare the base content revision with the current one. Recheck policy, relevant decisions and caller authority at commit. A changed content revision can conservatively block a proposal even for an unrelated edit. A listening note alone leaves the content revision intact. Explain conflicts and offer a fresh preview.
3. **Apply directly.** Commit all permitted changes, actor, reason and receipt in one SQLite transaction. Preserve enough history to restore a prior version through a new edit. A run without edits creates no content revision.
4. **Save alternatives only with `--propose`.** Store the nominated plans together, each bound to its project, base, exact inputs, renderer, recipe version, auditioned ranges and impact. Give each plan an ID and expiration. Saving alternatives leaves the active content revision unchanged. At `cue apply ID`, recheck the plan and commit the stored operations without rerunning the script. A competing selection invalidates the older alternatives.
5. **Retry safely.** Repeating a successful proposal application returns its historical receipt, even if another edit has since replaced it. For direct edits, supply `--key ID` on the first invocation and retries. Bind the key to the project, caller, script digest and arguments. Return the original receipt on an identical retry and reject conflicting reuse.

Conflict detection protects the write. Approval and listening coverage follow the actual impact. A change to one placement can force a new preview while leaving every original performance approved. Retain evidence cited by decisions and active proposals. Disposable scratch data and expired handles can be reclaimed.

### Generation and external recordings

Use the production's chosen cloud strategy for drafts and final takes, subject to the same budget and authorizations. Keep local review, editing and rendering available without provider access. Accept imported recordings and reusable sound clips with accurate provenance. Never attribute external work to a cloud provider by default.

Defer installing and dispatching local models through Cue. The [local sound test](cue-research.md#the-glass-dog-and-local-sound-generation) found useful individual sounds, with considerable manual work to meet timing and performance directions. Revisit a local provider if repeated productions justify the installation, model management and authorization work. Keep spending permission, editorial decisions and human approval separate.

### Remote work

Scripts can prepare local quotes. The host issues spending grants through a separate trusted channel. A grant specifies scope, permitted provider and attachments, amount, and expiry. Submission checks the frozen request, current authority, cache, and available funds. Persist the request identity and reservation before sending. A second process cannot spend the same balance or resubmit an outstanding job.

An ambiguous timeout retains the hold and requires reconciliation. Retry safe status and billing reads. A local budget controls submissions. The final provider charge can exceed a reservation. Expose estimates, outstanding holds, confirmed charges, and overruns separately. Committing a local edit never triggers paid regeneration.

### Failures should point to a useful next action

```json
{
  "error": "STALE_PLAN",
  "proposal": "p_2",
  "changed": ["scene:01.edit"],
  "message": "The scene changed after the audition. Preview against its current edit.",
  "next": "cue history scene:01",
  "committed": false
}
```

Script errors include the call site, symbol, and expected units. Media failures identify the asset and range. Permission failures identify the missing capability. Omit credentials and embedded reference audio from diagnostics.

## 11. Host architecture

```text
                 Agent or human operator
                       /          \
             Short commands     Starlark evaluator
                       \          /
              Typed operations and capabilities
                            |
            Snapshot, validation and impact analysis
                  /         |           \
          Audio graph   Project ledger   Provider jobs
             |              |                  |
         Render cache   SQLite + files    Cloud adapters
```

**The production API is independent of the interpreter.** Go domain types express snapshots, edits, timing, impact, and receipts. Adapters convert their arguments and results at the boundary. No Starlark values, command-line parsing, or subprocess calls belong in the production API. An additional client can reuse the same behavior without embedding a shell. Conformance tests compare the impact and artifact identities of equivalent commands and scripts.

### Libraries and recipes

A library exports reusable functions. A recipe is a runnable workflow with a declared input schema. Both declare an API version and requested capabilities. Discover them through `cue api libraries` and `cue api recipes`. Use `cue show @project/review-bells` to inspect a recipe's source, requirements, and pinned dependencies before invoking it.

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

Run it with `cue run @project/review-bells --arg sound=bell`. The host validates arguments as data. Built-in, strategy, and project names have separate namespaces. The recipe registry records source digests, parameter schemas, and API requirements. A named run uses the committed version. An explicit script path runs the supplied file. Record the exact script and imported dependency digests in the receipt. Detect incompatible versions before execution.

### Access and resource limits

| Origin | Execution rule |
| --- | --- |
| Agent-supplied file or stdin | Execute only on explicit invocation under the caller's granted capabilities. |
| Built-in recipe | May implement a documented shortcut. Follow identical domain checks. |
| Project or third-party strategy | Inspect as data by default. Require explicit invocation or an authorized, version-pinned import. |

A recipe can request capabilities such as `project.read`, `audio.render`, and `project.edit`. The host grants only the intersection of caller authority, execution policy, and declared scope. Preview permits private staging under the applicable capabilities. Persistence requires separate commit authority. A project cannot grant itself permission. Libraries cannot expand the caller's authority. Disallow module initialization that changes the working copy or emits output.

Keep provider credentials, direct database access, ambient filesystem reads, process execution, and network sockets outside the interpreter. Bound interpreter steps, argument sizes, graph size, decoded frames, memory, scratch space, output media, and elapsed time. Host operations consume these budgets even when a single expression invokes them. Support cancellation between audio blocks. Run untrusted code only with isolation and enforceable hard limits. If unavailable, decline untrusted execution while retaining inspection.

### What must be true and what can evolve

| Required behavior | Simple first implementation | Optimization if measurements warrant it |
| --- | --- | --- |
| Immutable audio with repeatable results | Eager renders with provenance, reuse of the current decoder and unchanged renders within a run | Lazy evaluation, range rendering, and bounded caches shared across runs |
| Private staged changes | Shared immutable media, a private set of edits, and an atomic validated commit | Incremental impact calculation and finer conflict detection |
| Stale changes cannot overwrite new work | Conservative revision check | Track actual reads, writes, and collection membership |
| Auditioned choice stays identifiable | Retain candidate media, input identities, and edit operations | Deduplicate graph nodes and cached intermediates |
| Consistent help and bindings | Small typed registry with tested examples | Generate reference pages and richer introspection |

A partial render must remain equivalent to the same range of a full render. Optimize only after measuring real workloads. A graph, when used, is an internal description of inputs and operations. An agent never has to construct it manually. See [incremental rendering](cue-research.md#incremental-rendering) and [shared cache measurements](cue-research.md#sharing-rendered-audio-across-working-copies) for the workloads that justified optimization in the prototype.

## 12. Implementation sequence

Start with a small working production and expand only where the next editorial decision requires it. Treat the full command and API lists as a target. For each milestone, implement only the operations its production test requires.

1. **Make one scene reviewable.** Start from a source, record the brief and voice choices, write an addressable script and import a performance. Reopen from a nested directory, hear the scene and explain the next decision using embedded guidance alone.
2. **Complete a correction.** Find a problem by ear, choose a remedy under policy, compare three independent previews and apply one exact choice. Also test a direct edit, an interrupted review, a failed script and a stale proposal. Verify that original recordings remain available and that playback grants no approval.
3. **Carry the work across scenes.** Compare recurring words and sounds, reuse a treatment, assemble a program and export a playable delivery. Hand the project to another session. It must recover what was heard, which decisions still apply, what remains unapproved and which recordings can be reused after an edit.
4. **Connect authorized generation.** Add cloud estimates, optional audition quotes, grants, submission and reconciliation. Exercise interrupted work and competing reservations with simulated requests before using a live provider. Complete a production from fresh material and verify spending and delivery independently.

**Release test.** Can a fresh agent discover a problem, construct a useful experiment, preserve a good performance and leave another agent enough evidence to continue? Use the [production test](cue-research.md#next-production-test) to identify obstacles. Use the [controlled comparison](cue-research.md#controlled-interface-comparison) for claims about efficiency.
