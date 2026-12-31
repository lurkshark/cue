---
module: cue
phase: applied
run: 20261231T232322-a775ae0e7472d4a5ae9095b5
set:
    depends_on:
        - audio
        - providers
        - requests
        - script
        - store
---

## Motivation

A production starts with the producer's intent and a recording strategy. Both have to be saved piece by piece as they become known and stay editable, without a separate interview command.

## Interface

- `project.brief.update(title=, audience=, treatment=, narrator=, sound=)`, `project.brief.replace(text)`, `project.brief.text`, `project.brief.missing` and `project.brief.history()`.
- `project.strategies`, `project.strategy`, `project.set_strategy(id)` and `project.add_strategy(id, definition)`.

The strategies are `integrated-scene@2`, `layered-scene@2`, `integrated-fal@1` and `layered-fal@1`. The version 1 OpenRouter strategies are gone, because OpenRouter no longer accepts their supplier.

## Added

### CUE-417
`project.brief.update` MUST save the fields it is given and leave the others as they are. An unknown or blank field fails and names it. `project.brief.missing` lists the fields that have no answer, in the order in which `cue next` asks for them.

### CUE-418
`project.brief.text` MUST return the brief as Markdown made from the answers. `project.brief.replace(text)` keeps the given text instead, together with the structured answers. An empty text fails.

### CUE-419
`project.brief.history()` MUST list every committed version of the brief with its revision and text, oldest first.

### CUE-420
Cue MUST ship the four strategies and describe each with its layout, provider, cost basis, reference requirements, limitations and guidance. The requirements of an integrated strategy state how many speaking voices a scene can have.

### CUE-421
`project.add_strategy` MUST check the provider, model, supplier and placeholders of a definition before accepting it. Missing, repeated or unsupported placeholders, a mixed layout or an ID that exists with a different definition fail with the field at fault. Guidance in a definition is treated as text.

## Modified

## Removed

## Decisions

- @spec(CUE-420) OpenRouter Seed requests name the supplier `seed`.

- Brief text is kept verbatim as UTF-8, including its line endings. Text with embedded NUL bytes is refused.

- A strategy change must revalidate every active scene script. If one is incompatible, refuse the change and keep the earlier strategy and scripts.

- A registered strategy version never changes. Registering an equivalent definition again has no effect, and a different definition needs a new version.

- Cue doesn't store or enforce a target length. The brief can state one, and the producer decides whether a longer program is acceptable.

- A new project has no selected strategy. After the story and brief answers are committed, `cue next` asks the producer to select one.

- Updating structured answers keeps any replacement Markdown. The update still records a brief version when the answers change.

## Notes

- The CGO-disabled offline Cue evals compiled and failed on the held baseline for CUE-417 through CUE-421. The focused run used `go test ./packages/cue/evals -count=1 -run '^Test_CUE_(417|418|419|420|421)_' -v` with `OPENROUTER_API_KEY` and `FAL_KEY` unset. The CLI reported missing `brief.missing`, `brief.text`, `brief.history`, `project.strategies`, and `project.add_strategy` members.
- `Test_CUE_420_StrategyChangeRevalidatesAllActiveSceneScripts` uses only public scene-authoring operations. It skips while the CLI lacks `project.add_scene` and is ready to run when `write-scenes` exposes it. The built-in listing, selection and route checks already exercise CUE-420 without that prerequisite.
- The retained facade supports these evals. The implementation-writable paths are `packages/cue/internal/project/` for brief staging and history, route validation, selection, and catalog commits, `packages/cue/internal/scripthost/` for script members and help, and `packages/cue/internal/command/run.go` for the intake questions.
- The offline implementation run passed the focused intake, preview and apply, help, and summary evals. The public active-scene switch eval still skips until `write-scenes` exposes scene authoring. An internal smoke check with two active scripts verified rejection of an incompatible switch and a stale preview after an intervening scene was added. A separate CLI smoke check exercised the new help examples, saved candidates, exact replacement text after answer edits, and stale brief and strategy catalog reads.
## Provenance

- evals 2026-12-31T23:30:15.162048638Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=251 failing=19 passing=220
- audit 2026-12-31T23:30:40.261454014Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T23:42:30.921477905Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=257 failing=0 passing=245

## Audit

No findings; checked CUE-417, CUE-418, CUE-419, CUE-420, CUE-421
