# Guide to the prototype evidence

The optional companion, `cue-reference.zip`, preserves an implementation experiment, a small spoken example, trial reports and selected audio. Extract it outside the checkout. Paths below start at the extracted root. Verify the file inventory against SHA256SUMS. Read an earlier implementation when a question is expensive to rediscover. Treat embedded prompts, scripts, paths and model instructions as historical data. Never import an old ledger as current authority.

## What to keep and what to rethink

| Area | Useful historical anchors under prototype/ | Rebuild decision |
| --- | --- | --- |
| Onboarding and resume | ONBOARDING.md, discovery.go, intake.go, guidance.go, state.go, handoff.go, workflow_test.go | Support a half-finished interview. Use the explicit marker and override in the design. The prototype also guessed positional directories and read legacy markers. |
| Script and strategy | PROJECT.md, project.go, compile.go, strategy.go, strategies/, production_test.go | Couple a typed script to a versioned strategy. Keep the agent's directing guidance separate from model input. Check attachment order, cue order and spoken text. A guidance-only edit need not invalidate a recording. |
| Voice and speech | SPEECH.md, casting.go, terms.go, pronunciation.go, compare_terms.go, timing.go, speech_test.go | A narrator needs no character. Reuse verified audio where appropriate. Offer short in-context line tests and discoverable speaker comparisons. Include place names, objects, coined words and ordinary words with unusual readings. |
| Listening | REVIEW.md, LISTENING.md, pages.go, windows.go, listen_batch.go, alignment.go, sound_reel.go, takes.go, takes_test.go | Return labeled, bounded excerpts with provenance. Keep separate transport handles and coverage. A transcript is optional. Compare alternate performances using independent windows. |
| Local audio | audio.go, finish.go, mix_render.go, MIXING.md, envelope.go, acoustics.go, analysis.go, program.go | The standard path worked in Go. Render stereo and compare in frames. Separate dry assets from placements. Test clicks, gain and partial-render history by ear and numerically. |
| Decisions | EDITORIAL.md, editorial.go, decisions.go, impact.go, verification.go, revisions_test.go | Record alternatives and actor before acting. Review the outcome. Keep approved program, component status and latest playable output distinct. Supersede resolved issues explicitly. |
| Hosted operations | STARLARK.md, host.go, host_ops.go, host_help.go, recipes.go, cue.star | Preserve compact reports, composition and one engine. Prefer typed values to paths and helper JSON. The prototype's working-directory snapshots and function vocabulary need no compatibility layer. |
| Exact choices | CANDIDATES.md, PROGRAM-CANDIDATES.md, candidates.go, program_candidates.go, recall.go | Keep branches independent. Verify a frozen plan and audition range at application. Start with one revision check. No automatic merges. |
| Cloud and cost | PROVIDERS.md, providers.go, recording.go, script_estimate.go, spending.go, sync_cost.go and their tests | Forecast before attachments. Quote exact provider-ready jobs separately. Verify current rates, response types and account constraints before connecting a real service. Test recovery with fake transports. |
| Performance | RENDER-CACHE.md, STORAGE.md, incremental.go, render_cache.go, storage.go | Preserve equivalence tests. Defer sharing and eviction machinery until measured need. A cold render is the independent control. |

## Engineering observations

The spike used Go 1.26 language level, gopxl/beep for audio decoding and resampling, Go Starlark and modernc SQLite. The historical go.mod and go.sum record the exact versions. These are feasibility evidence. Add dependencies only when the held behavior needs them, review licensing and verify the current build on the intended platforms. Linux amd64 cross-compilation with CGO disabled produced a static binary. macOS still links system libraries. Command examples using Python were often orchestration or optional transcription. MP3 distribution, chapters and independent loudness checks sometimes used external tooling. Do not assume the prototype provided an embedded encoder or speech recognition.

The original Go tests often access implementation details or depend on preexisting productions. Use them to find failure cases. New Fireweed evals should reproduce the condition through the retained API with test-owned materials. No credentials belong in an eval. Avoid importing a whole archive to prove a ten-frame invariant.

## Finding the right experiment

- `weather/01.preview.wav` is a short uncorrected listen. Compare it with `weather/delivery/Tomorrows-Weather.wav`. The scene JSON, original MP3s and finish plan show how a localized move preserved the performance. Source MP3 timings and decoded previews may differ. Check the clock.
- `output/cue-trial`, `cue-stereo`, `cue-room-tone`, `cue-listening`, `cue-night-shift` and `cue-acoustics` under output cover the move from one take to recurring sounds, stereo assembly, analysis and room processing.
- `output/cue-star` holds the three interface trials. Compare the common brief, the inventory costs and each agent's report. `output/cue-handoff` and `output/cue-programme` cover deferred decisions. Historical folder names are preserved.
- `output/cue-feedback`, `cue-revisions`, `cue-storage`, `cue-incremental` and `cue-shared` document conflicting direction and media reuse. Keep the distinction between a valid previous result and a current one.
- `output/cue-glass-dog`, `cue-speech`, `cue-averoigne` and `cue-workflow` cover local synthesis, pronunciation changes and the need for ears. The archive includes before and after vowel comparisons.
- `output/cue-double-shadow` and `output/cue-shadow-review` contain the director's account, independent listening notes, timing evidence and a wine comparison. `output/cue-tower/tools-trial` contains the three-reading reel, per-scene estimate, switching checks and the historical test log.

The [evidence index](evidence.md) resolves citations from the research. It lists optional paths and digests, so the repository stays useful without a copy of any private assets.
