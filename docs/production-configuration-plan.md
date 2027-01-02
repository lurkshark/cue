# One performance, one mixer, a separate score

**Status: historical design background.** The Fireweed changes 0224–0250, proposed in [#138](https://github.com/lurkshark/cue/pull/138), were written from this plan. Where they differ, the changes and module specs govern. Don't author new changes from this document. It was reviewed against commit `6b13423`, and its links to internal files describe the code at that time. The [production contract](../SYSTEM.md), module specs and approved changes govern implementation.

## Goal and scope

Cue produces radio drama through an agent using Starlark, a CLI and MCP. Today four versioned presets combine two creative choices (record the scene together or in layers) with two routes for Seed (OpenRouter or fal). Music cues never reach either scene generator. Integrated scenes can overlay imported audio, while layered scenes also support separate cue tracks. A producer who wants integrated acting, editable rain and a recurring generated score has no single configuration that describes the production.

**Agreed direction.** Give every scene one primary performance containing all dialogue. Its edited audio establishes the timeline. Configure effects and ambience independently. Keep the score separate, whether supplied or generated. Use one scene mixer for every combination. Choose models and providers independently of the creative roles, within their capabilities.

**Two delivery milestones**

1. Record dialogue and a door slam together, add separate rain, and place one imported theme in two scenes. Replace the rain without recording another word.
2. Generate that theme with Google Lyria 4 through an authorized order on the producer's choice of OpenRouter or fal. Audition it, select a take and reuse the same placement and mixing workflow. Replacing the theme leaves dialogue and effects reusable.

Cue has no external users and [permits breaking changes](../SYSTEM.md). Retire the public strategy registry, versioned preset IDs, custom strategy templates and layout switches. Keep “integrated” and “layered” as explanatory terms in intake if useful. There is no migration or alias requirement. Preserve existing project files on format mismatch and preserve history within the new format.

Start with project-wide settings. Defer per-cue overrides, arbitrary recording groups, separate actor timelines and source separation. The API spelling, selection rules and defaults below are proposed decisions for the change author to settle in specs.

**Music provider scope.** [OpenRouter](https://openrouter.ai/google/lyria-4) and [fal](https://fal.ai/models/google/lyria-4) both list `google/lyria-4`. Support both in milestone 2. Other providers are out of scope for this milestone. Step 5 records the public API findings and remaining checks.

## Producer experience

During intake, ask one creative question at a time. Should the door slam be part of the actor's performance, or should the editor be able to move it later? Does the producer want to supply music, commission it, or leave the production unscored? Recommend compatible routes with reference requirements, limitations and cost basis. Show an estimate when inputs suffice. Record the resolved choices so future changes in defaults cannot reroute a project.

| Role | Allowed sources | Unit of work |
| --- | --- | --- |
| Performance | `generated`, `imported` | One per scene, including all dialogue |
| Effects | `performance`, `generated`, `imported`, `none` | Embedded or one recording per effect cue |
| Ambience | `performance`, `generated`, `imported`, `none` | Embedded or one recording per ambience cue |
| Score | `generated`, `imported`, `none` | One job per named piece, reusable across cues and placements |

Proposed Starlark for milestone 1. The method is new. The model strings come from this checkout's [provider constants](../packages/providers/internal/exchange/client.go).

```python
project.configure_recording(
    performance={"source": "generated", "model": "bytedance/seed-audio-1.5/text-to-audio", "via": "fal"},
    effects={"source": "performance"},
    ambience={"source": "generated", "model": "bytedance-seed/seed-audio-1-5", "via": "openrouter"},
    score={"source": "imported"},
)
```

For milestone 2, the same project can switch just the score to generation. Both services use the same model ID. Either `via="openrouter"` or `via="fal"` selects one route per request.

```python
project.configure_recording(
    score={"source": "generated", "model": "google/lyria-4", "via": "openrouter"},
)
```

- Require all four roles on initial configuration. Later calls replace only named roles, preserving all others. Replacing a role clears its old route. Require a supported model and provider for `generated` and reject route fields elsewhere. Resolve supplier and prompt construction in the adapter. Never silently substitute a route.
- A generated role can use an explicitly supplied take with imported provenance. An imported role produces a recording requirement and no paid request. Reject `none` when an active cue or linked placement needs that role. Name the conflicts and allow their explicit removal in the same preview. Keep an unused piece in the library.
- **Score** means music added for the listener. Keep its brief, timing, duration and cast-free request separate from performance prompts and estimates. **Diegetic music** comes from within the story. Script a ringtone as an effect or a radio as ambience. Use an explicit cue flag for in-world music so the compiler can distinguish it without guessing from prose. On a capable route, allow only the flagged sounds and forbid unsolicited underscore. Keep the default music exclusion otherwise. Block unsupported combinations before ordering. Preserve spoken dialogue that mentions music.
- Store declared contents with a supplied performance. Treat unknown or mixed contents conservatively for stems and speech detection. A generated take retains the roles requested at recording time. Listening establishes what was actually recorded. A configuration change cannot turn an old mixed recording into isolated dialogue.

## Implementation sequence

Steps 1–4 deliver milestone 1. Steps 5–6 deliver milestone 2. Check both music APIs against documentation early, independently of the mixer work. Each step may need several focused Fireweed changes. Keep callers building across module changes by introducing the new contract before retiring its predecessor. Advertise only working features.

### 1. Derive one recording plan

Start at the public [requests interface](../packages/requests/api.go) and [spec](../packages/requests/SPEC.md), especially REQ-006–015. Today [scene compilation](../packages/requests/internal/recording/compile_scene.go) and [required recording jobs](../packages/cue/internal/project/recording_check.go) make separate layout decisions. Replace those decisions with one deterministic description of required jobs, including jobs without a generation route. The requests module receives values and performs no project reads or provider calls. Cue supplies project state and permissions.

- Give each cue one owner. Keep the scene job `performance`. Key independent sounds by scene and stable cue ID, reserving `performance`. Music cues reference project pieces. Keep placement IDs distinct. Report source, included cues, model inputs, blockers and price basis as applicable.
- Seed accepts timed direction and permitted voice references. Enforce three speaking voices on OpenRouter and six on fal, with fal clips of 2–30 seconds and at most 15 MB. Drama accepts ordered speech turns with Fish voice IDs. Reject embedded effects and ambience for Drama. Keep pauses in Seed's direction or in assembly for Drama. Treat pauses in imported performances as recorded unless explicitly edited.
- Filter cues before constructing prompts, validating the model timeline and estimating duration. Keep script validation for all cues. Update the hardcoded music instruction in [Seed direction](../packages/requests/internal/recording/seed_direction.go) and the agent guide together. Preserve audition and line-test routing from [CompileLine](../packages/requests/internal/recording/compile_line.go), including the fallback when no Seed route exists. Choose Seed performance first, then generated Seed effects, then generated Seed ambience, then the bundled OpenRouter Seed route. Score settings never choose a casting route.
- Return the performance first, then independent sounds in script order. List each score piece once at project level. Use the same plan for forecast, compilation, orders, missing work, selection, approval, repairs and delivery. Scope approval inputs to each job's actual material. Keep request identity separate from treatment, placement, editorial guidance and authorization.

**Exit check.** Cover equivalents of all four current presets, the hybrid example, imported-only and disabled roles. Assert exact prompts, references, blockers and prices. The door appears once in the performance, rain gets one separate job and score timing contributes to neither. A disallowed route names the role. A missing voice reference blocks only dependent work.

### 2. Consolidate scene mixing before exposing hybrids

Capture synthetic fixtures for each current path first. Include zero placements, a replacement over an envelope, a moved line anchor, a loop in a fixed-length gap, a reflection tail, an overload and removal of the last placement. Compare samples, source mappings, resolved positions, errors and listening coverage. Preserve valid behavior and specify intentional differences.

Unify [placement resolution](../packages/cue/internal/project/script_mix.go), [stored mixes and replacement](../packages/cue/internal/project/script_mix_store.go) and [layer rendering](../packages/cue/internal/project/script_layer_render.go) into one scene recipe. Use the existing [mix library](../packages/mix/SPEC.md) for sample processing. Program arrangement and mastering remain downstream.

1. Open the edited performance. Map confirmed anchors through edits and insert validated gaps once. Check cuts against actual base audio and confirmed speech. Keep fixed placements fixed and flag affected timing for confirmation. Preserve unresolved anchors and final-pause checks where the performance owns the pause.
2. Resolve envelopes and replacement intervals against the base. Preserve independent track edits, fixed audio, trims, gain, pan, fades, normalization, loops and tails. A linked track follows its selected take and edit. A fixed audio placement keeps the original bytes. Suggestions skip embedded cues. A replacement suppresses only the intended base interval.
3. Offer automatic ducking only where isolated dialogue is available. For a scene or program placement spanning mixed or unknown material, reject automatic speech detection and suggest manual levels or fades. Include overlaps and crossfades in this check. Preserve the assembled program clock.
4. Use the same recipe for previews, short listens, checks, scene renders and program inputs. Preserve bounded decoding, overload reporting, repair mappings and listening coverage. Revalidate stored mixes when takes, edits, placements or configuration change, including provider arrivals. Check [scene render caches](../packages/cue/internal/project/scene_render.go), [program playback](../packages/cue/internal/project/script_program.go), delivery and historical playback before removing alternate dispatch.

**Stem contract.** For an isolated base export `dialogue`. Otherwise export `performance` and identify embedded or unknown content. Effects and ambience stems contain only independently placed audio. Diegetic music stays with its owner. On the scene clock, base + separate effects + separate ambience = `unscored`, and `unscored` + `music` = `master`. Route linked score placements to `music`. Keep fixed sounds in effects by default unless explicitly classified. All outputs have equal lengths, including silence under tails. Program-only music enters after scene rendering. No promise of additive stems after program mastering.

**Exit check.** Use one rounding policy for the ordinary master and stem export. Test fractional gains, suppression, overloads in groups and sample-exact sums under MIX-020–027 and CUE-490–508. A short audition equals that range of a full render. Cold and cached renders agree with and without stems. Replacing a take after removing every placement cannot replay the old mix. No output claims to isolate embedded effects.

### 3. Replace the registry and expose configuration

Update the [Cue spec](../packages/cue/SPEC.md), [Starlark intake](../packages/cue/internal/scripthost/intake.go), storage, script inspection, preview and apply, CLI and MCP guidance, examples and eval fixtures. Replace CUE-420–421 and revise CUE-581, CUE-634 and CUE-645. Bump the project format and preserve `PROJECT_FORMAT` rejection without writes. Keep imported music usable during the transition to named pieces. Enable generated score only after step 5.

Validate the final staged configuration against every active scene. Reject structural conflicts atomically. Report missing recordings and references as work still needed. Preview jobs added, removed, changed and reusable, affected approvals and timing. Recheck read dependencies, policy and open issues on apply. Preserve old takes, selections, receipts and immutable history. Flag a newly embedded cue with a surviving placement for resolution so it cannot play twice unnoticed.

**Exit check.** With one rain cue, switch only ambience from OpenRouter to fal. Only the rain request changes. Then move effects out of the performance. The performance needs review and the door gets a job. Rain remains reusable. Restoring a prior request finds its verified take. A failed or stale change leaves prior settings intact. Changing only the score source leaves all non-score requests unchanged.

### 4. Make the score reusable, starting with imports

Give each piece a stable project ID, brief, target duration, revisions, candidate takes and at most one current selection. Extend [take ownership](../packages/cue/internal/project/recording.go) to identify a piece independently of any scene. Reuse sound storage and editing. A scene music cue links to a piece and has local placement timing. Preserve that link across script editing, export and reimport. Keep requested piece duration separate from each use's trim or loop.

Support linked piece placements in scenes and directly in the program for transitions and credits. Preserve existing fixed audio placements. Linked uses follow an explicit take change. Historical renders, earlier arrangements and frozen candidates retain the actual take and edit. Flag incompatible trims, missing takes and unplaced required cues. Keep unused library pieces out of production totals. Expose create, inspect, import, audition, select and place through Starlark. Have `cue next` distinguish a missing piece, a piece awaiting selection and a required cue awaiting placement.

**Exit check.** Use one imported theme twice with different treatments. Moving an entrance affects only its placement. Selecting another take previews all linked uses, including program placements. Recheck affected decisions, issues and listening ranges. Performance approvals survive. Retiring one scene preserves the other use. Program tails extend delivery correctly. Copy and backup retain the audio and provenance under Cue's existing spending rules.

### 5. Support Lyria 4 on OpenRouter and fal

Public documentation checked January 2, 2027. Both providers list **$0.10 per track** and describe tracks of roughly **45 seconds to 5 minutes**. Recheck rates, terms and API details when authoring changes. Treat the figures below as dated fixtures. Use one brief and two independently testable adapters.

**Piece length and cost.** Start with text prompts for instrumental score. Include target duration and “instrumental only, no vocals” in the direction. Treat duration as guidance and measure the actual recording. For a 12-second sting, offer an excerpt of an existing theme, an import, or a longer generation with an explicit plan to trim it. Never silently change the length or budget. Allow short placements. A 60-second theme used for 12 seconds in one scene and 30 in another costs one generation. Check that the selected audio covers both excerpts.

Extend PRV-015 and CUE-576–577 with a per-track billing unit. At the published rate, estimate and suggest a reserve of 100,000 USD micros per distinct new track. Never multiply by duration or apply the duration buffer. Keep estimated cost separate from settled charges. The current OpenRouter catalog query filters for speech, and the fal lookup requests only Seed. Extend both. Keep the existing unpriced path when a rate is unavailable.

#### OpenRouter

- The [model guide](https://openrouter.ai/google/lyria-4/llms.txt) documents `POST https://openrouter.ai/api/v1/chat/completions`, bearer authentication with `OPENROUTER_API_KEY`, `model` and `messages`. The [endpoint catalog](https://openrouter.ai/api/v1/models/google/lyria-4/endpoints) lists Google AI Studio (`google-ai-studio`) and `pricing.request = "0.1"`. The token prices are zero. Pin the supplier with [routing controls](https://openrouter.ai/docs/guides/routing/provider-selection.md) and disable fallbacks. The model guide excludes EU in-region routing.
- **Audio format, settled in changes 0241 and 0247.** Lyria 4 returns audio only with `stream: true` and `modalities: ["audio", "text"]`. Omit the `audio` object. The observed responses were SSE with the whole song in one event, as base64 MP3 in `choices[0].delta.audio.data`, ending with `data: [DONE]`. The [general audio guide](https://openrouter.ai/docs/guides/overview/multimodal/audio.md) describes PCM16, which doesn't apply to these bytes. Decode multiple audio events as a precaution.
- The model guide lists `seed` as an accepted parameter. Use it to request another rendition of the same brief without changing the brief.
- Allow ten minutes for the music request instead of the two used for speech. No generation time is recorded for the observed requests, and a timeout can lose audio that was charged.
- Capture the generation ID and cost evidence for [charge lookup](https://openrouter.ai/docs/api/api-reference/generations/get-generation.md). Test stream errors, missing final events and corrupt or text-only output. Keep interrupted attempts recoverable for billing. A generation ID alone does not establish audio recovery.

#### fal

- The [model API](https://fal.ai/models/google/lyria-4/api) and [queue schema](https://fal.ai/api/openapi/queue/openapi.json?endpoint_id=google/lyria-4) document `POST https://queue.fal.run/google/lyria-4` with `Authorization: Key $FAL_KEY`. Validate the final `prompt` at 1–5,000 characters. Duration goes in the prompt. `output_format` supports MP3 (default) or WAV. Keep safety checking enabled.
- Persist `request_id`. Under the same model path, poll `/requests/{request_id}/status` and fetch `/requests/{request_id}` after successful completion. Check terminal errors as described in the [queue guide](https://fal.ai/models/google/lyria-4/llms.txt). Keep Cue's host checks, redirect refusal, size limits and key-free media download. The schema declares `audio.url` but the example shows `audio` as a URL string. Test both representations with identical validation. Lyrics are optional. No seed field has been confirmed, so refuse one on this route.
- The [public API page](https://fal.ai/models/google/lyria-4/api) quotes the same rate for both file formats. The pricing endpoint requires authentication. Verify its exact unit label before parsing it. Keep Cue's existing fal settlement workflow until charge evidence is available.

#### Shared implementation and acceptance

Reject unsupported settings with a field-specific correction before submission. If one route is blocked, document the missing capability and continue the other route and imports. Keep the outstanding route in scope.

- **Transport.** Extend [providers](../packages/providers/SPEC.md) for the verified protocol. Existing speech endpoints and fal polling paths are model-specific. Specify authentication boundaries, cancellation, size limits, accepted result hosts, errors, prices and charge evidence. Use injected transport and synthetic replies. Keep keys and signed URLs out of output and persistent metadata.
- **Compilation.** Compile a project piece independently of any scene. Freeze the route and exact generation inputs, including supported controls and target duration. Exclude placements, scene text and voice attachments. A new variation needs a deliberate changed generation input such as a revised brief or a seed on a route that supports it. A new seed doesn't mark the piece for review. Preserve reuse of identical requests.
- **Planning and ordering.** Extend [order parts](../packages/cue/internal/project/orders.go), storage, [submission](../packages/cue/internal/project/order_submission.go), sync, recovery and receipts to carry the piece target. Expose piece compilation and ordering through the existing script workflow, including before first placement. Count a required piece once across all active uses. Deduplicate by request digest. Recheck a piece against its committed inputs, independently of which scene first used it. Moving a placement cannot invalidate a grant.
- **Spending.** Extend CUE-573–601 to cover project pieces. Revise CUE-576 so a missing score take follows its configured source. Keep CUE-592 first-take selection scoped to scene jobs. A preview never spends. Only submission can start a purchase. Freeze exact inputs, price basis and references. Require a valid grant and budget, explicit positive reserves for unpriced parts and an atomic hold before sending. Never send a held part twice. Resume collection with a stored provider ID when supported. Keep an ambiguous attempt uncertain with its hold pending reconciliation. Never assume a zero charge.
- **Selection.** Verify complete, decodable, nonsilent audio. Keep returned score takes available for audition. Require explicit selection for the first score take and replacements. Existing scene first-take behavior remains separate. A late result for a superseded brief cannot overwrite current work. A revised brief marks the piece for review while the old selection remains playable.

**Exit check.** Run offline evals for each provider. Order one theme for two scenes. Interrupt collection after saving the remote ID and resume it where supported. Also simulate a lost reply before an ID is saved, concurrent submission, a rejected request, invalid audio and a stale brief. Verify at most one send and one hold per part, accurate settlement and no lost selection. A new placement incurs no purchase.

Switch only the score provider after preparing an order. The score request digest changes and the stale part cannot be sent. Preserve the frozen order, existing receipts and takes, and unrelated valid parts. Buying a new recording on the other route requires a new order and grant. A missing key, timeout or rejection must never trigger automatic failover or send credentials to the other provider.

### 6. Verify the full production and retire old branches

Repeat the first milestone with generated music once per provider using offline fixtures. Have a fresh process follow `cue next` and embedded help through selection, mixing and delivery. Include an unscored scene, isolated dialogue, an imported performance of unknown composition, a missing reference, insufficient funds and an unavailable route. Check public CLI results, MCP preview parity, costs and delivery provenance. Fetching audio never counts as listening.

**Exit check.** Trace every independent placement and the primary recording to its source. Embedded cue coverage remains an editorial judgment. Replace the theme with a different equal-length take at unchanged positions. The scene master changes, `unscored` stays sample-identical and no performance or effects request changes. Remove obsolete APIs, branches and examples after their replacement coverage passes.

## Handoff to the coding agent

The changes exist, so take the next step from `fireweed status` and the [workflow](../README.md). The first and third points still apply when implementing them.

1. Read [AGENTS.md](../AGENTS.md), [SYSTEM.md](../SYSTEM.md), [design intent](../cue-design.md), the [workflow](../README.md) and relevant module specs. Check `fireweed status` and the projected requirements. Changes 0195–0223 landed in `d303802`. Preserve the behavior covered by the [archived changes](../changes/archive/), especially 0210–0211 (IDs and stale mixes), 0213–0216 (authority and review), 0220–0221 (unfinished work and ordering) and 0223 (copied permissions).
2. The changes follow the sequence above: 0224–0230 cover steps 1 and 2, 0231–0235 step 3, 0236–0239 step 4 and 0240–0250 steps 5 and 6. Use `fireweed context <change>` before each step. Follow the repository's approval and worker workflow. This document grants no approval to advance the queue.
3. Keep evals on module public boundaries. Update protected design and README examples separately as features land. Run the checkout's offline verification with Go 1.26, `CGO_ENABLED=0`, provider keys unset, `go vet ./...` and `fireweed ci` on a full clone. Never use real provider keys, orders or live generation in development.
