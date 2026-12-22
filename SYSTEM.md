# Cue system

## Job

Help a fresh agent make a better audio drama with less intervention. The producer supplies intent and authority. The agent adapts, directs, hears actual audio and exercises judgment. Cue executes repeatable operations, records evidence and explains what is still open. A subsequent process can continue using the project and embedded guidance alone.

One portable Go executable. Short commands for discovery, resumption, inspection and consequential actions. Hosted Starlark for composition, comparison, iteration and compact reports. Both use the same domain operations, validation, diagnostics, storage and authority checks. Preserve behavior that improves the work. No legacy command, database or project format compatibility is promised.

## Current boundary

Fireweed owns the lifecycle. The applied module spec, held change, interface and phase context govern the work. The product design describes direction. Research records observations. Implement only the held slice. Record genuinely unspecified decisions as the playbook directs. If a conflict changes observable scope, return it to the author.

One Go module, github.com/lurkshark/cue, starts with one Fireweed module, cue. The root executable delegates to packages/cue/api.go. Run takes arguments without argv[0], streams and the caller's working directory via the process. Code under packages/cue/internal/ is disposable. Black-box evals under packages/cue/evals/ exercise the public facade with temp directories, isolated streams and repeated invocations. Name Go tests like Test_CUE_001_Boundary using the actual ID assigned at start. Keep tests independent of network, model weights, the old executable, private fixtures, absolute machine paths and time of day. Use small generated variants alongside the included examples. Keep the default build viable with CGO_ENABLED=0.

## Design constraints for applicable changes

- Use one resolver. Explicit --project names the exact root. Otherwise use the nearest .cue/project.json from the physical working directory upward, including unfinished intake. Stop at broken boundaries. Standalone tools remain independent. Resolve explicit input and output paths from the caller. A recipe never selects its own project.
- Return compact structured results with identity and revision where applicable. Diagnostics identify what failed and how to recover. Provide a next action. Keep media, sample arrays, reference data, credentials and full transcripts out of default text responses. Size any inline audio for its transport. Never treat retrieval as hearing.
- A voice is a speaker. Character, generation reference and listening samples are distinct optional associations. Preserve canonical words and stable cue IDs separately from spoken spellings, direction, model text and delivery route. Track proper nouns, places, objects and unusual terms across speakers. Treat alignment and transcripts as leads.
- Keep one authoritative committed revision. Prefer SQLite for facts and history, immutable content-addressed media and versioned text. Human-readable document exchange is explicit. Keep staged work private and changes atomic. Start with a conservative base revision check. Do not build a merge system. Reopen without a resident daemon or a previous interpreter.
- Preview by default. Direct apply commits an authorized local edit. Optional proposals freeze specific heard choices for later use. Keep originals, verify exact inputs, reject stale work and retry without duplicate effects. A listening note does not advance content. A render, an audition, a selection, a verified repair and a human approval mean different things.
- Delegated is the default, including when no policy is set. Agents may choose reversible local corrections. Consult the producer for significant creative changes or extra spending. Consultative requires a producer choice. Autonomous stays within the brief and authorized budget. Record expectation, observation, time, evidence, alternatives, choice, actor, rationale and verification. Never invent human approval.
- Preserve source rate and bytes. Use half-open ranges and identify the time coordinate. Keep exact frame positions through edits on a 48 kHz stereo working timeline. Target deterministic replays and equality between excerpts and corresponding full renders. Independent sound placement preserves reusable takes.
- No ambient filesystem, shell, environment, database or network access in hosted code. Bound host work as well as script work. Loading a project cannot execute its contents. Keep external submission outside scripts. Verify scope, exact request, permitted attachments, grant and local funds before purchase. Retain uncertain holds and reconcile actual costs. Prior trials confer no authority here.

## Scope

First make one imported performance reviewable offline. Then complete one reversible repair, carry choices across scenes, and only then connect authorized cloud generation. Check docs/roadmap.md at milestone boundaries. Keep help, examples and recovery instructions executable as the product grows. No live credentials or paid runs are required for development.
