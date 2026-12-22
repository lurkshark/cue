---
module: cue
---

## Motivation

Resume a producer conversation without repeating answered questions. Give the director a readable copy of agreed choices before scripting (design sections 3 and 10).

## Interface

Use cue.Run with the same project selection and JSON conventions as next. Begin after story import. No generation or provider configuration.

## Added

### new:brief
`cue brief` with one or more pairs of --approach, --audience, --sound or --strategy and a value MUST save supplied fields together, preserving omitted fields and the story. A changed brief returns exit 0 with project and a new revision. `cue show brief` MUST reopen the current project, revision and a brief object with the saved strings under the flag names without dashes.

### new:guide
Until scripting, next MUST return the current project, revision and next_args for brief with placeholders for the current unanswered question. Ask for missing approach or audience at stage brief before asking for strategy. With both known and no strategy, stage strategy MUST explain in guidance that integrated keeps one performance together and layered allows independent sound changes. With all three answers, stage scene MUST guide the director to prepare a voice and script. Sound is optional.

### new:brief-errors
A blank answer, unknown flag or strategy other than integrated or layered MUST fail with nonzero exit and error.code INVALID_BRIEF, preserving the entire brief and revision.

### new:bible
`cue export brief PATH` MUST write readable Markdown at a new caller-relative path containing the project, revision, source:story and all saved answers, returning exit 0 without changing revision. An existing file MUST be preserved with nonzero exit and error.code OUTPUT_EXISTS.

## Modified

## Removed

## Decisions
