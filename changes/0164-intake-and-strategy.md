---
module: cue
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

### new:was-cue-007
`project.brief.update` MUST save the fields it is given and leave the others as they are. An unknown or blank field fails and names it. `project.brief.missing` lists the fields that have no answer, in the order in which `cue next` asks for them.

### new:was-cue-009
`project.brief.text` MUST return the brief as Markdown made from the answers. `project.brief.replace(text)` keeps the given text instead, together with the structured answers. An empty text fails.

### new:was-cue-017
`project.brief.history()` MUST list every committed version of the brief with its revision and text, oldest first.

### new:was-cue-161
Cue MUST ship the four strategies and describe each with its layout, provider, cost basis, reference requirements, limitations and guidance. The requirements of an integrated strategy state how many speaking voices a scene can have.

### new:was-cue-162
`project.add_strategy` MUST check the provider, model, supplier and placeholders of a definition before accepting it. Missing, repeated or unsupported placeholders, a mixed layout or an ID that exists with a different definition fail with the field at fault. Guidance in a definition is treated as text.

## Modified

## Removed

## Decisions

- @spec(new:was-cue-161) OpenRouter Seed requests name the supplier `seed`.

- Brief text is kept verbatim as UTF-8, including its line endings. Text with embedded NUL bytes is refused.

- A strategy change must revalidate every active scene script. If one is incompatible, refuse the change and keep the earlier strategy and scripts.

- A registered strategy version never changes. Registering an equivalent definition again has no effect, and a different definition needs a new version.

- Cue doesn't store or enforce a target length. The brief can state one, and the producer decides whether a longer program is acceptable.

## Notes
