---
bases:
    CUE-420: b641043d
    CUE-421: 31af9f15
    CUE-634: 8cc5b3f7
    CUE-645: 04457d33
module: cue
---

## Motivation

The first creative choice is which sounds to record together. Four provider-specific strategy names conceal that choice and cannot describe a hybrid.

## Interface

Retire `project.strategies`, `project.strategy`, `project.set_strategy` and `project.add_strategy` including custom templates and versioned aliases. Use `project.recording` and `project.configure_recording` throughout CLI and MCP examples, receipts and introspection. Replace strategy-specific eval setup with equivalent explicit roles and retain coverage of the old creative combinations.

## Added

### new:retire-preset-names
Script discovery and execution MUST expose only the role configuration API for selecting production behavior. Old strategy members fail as unknown and stage nothing. New projects need no preset registry. Keep unknown-member guidance usable. Casting and help use the same selected roles as order preparation.

## Modified

### CUE-420
For each role Cue MUST describe the source, compatible routes, limitations, reference requirements, cost basis and guidance. Distinguish imported and embedded sources. State the speaking voice limit for each Seed performance route. Show the resolved provider and model for a generated role.

### CUE-634
For a new project `cue next` MUST lead through story and missing brief answers to recording configuration. Explain creative consequences of recording together or separately and choosing a score source. Offer compatible executable settings, identify required inputs in `fill` and ask one question at a time.

### CUE-645
`cue help record` MUST explain the configured performance, timing, separate sounds, music exclusions and acting constraints, with runnable correct and corrected examples. The Seed correction restores foreground timing order. Show the explicit in-world flag and keep unsolicited music out of performance and isolated sound prompts. Help text never enters model requests.

## Removed

### CUE-421

## Removed decisions

- intake-and-strategy: A registered strategy version never changes. Registering an equivalent definition again has no effect, and a different definition needs a new version.

- intake-and-strategy: A new project has no selected strategy. After the story and brief answers are committed, `cue next` asks the producer to select one.

- next: Present strategies as individual choices that pair each preset reference with its explanation. List the names of caller-supplied arguments, files and placeholders in `fill`.

- workflow-help: The corrected recording example demonstrates the integrated strategy's rule that foreground cue start times follow script order. Its `correction.before` and `correction.after` show the violating and corrected source excerpts next to the runnable corrected command.

## Decisions

## Notes

Walk from an empty project through intake, then run printed scripts using synthetic inputs. Check import-only and mixed settings, unknown old calls, API listings and help outside a project. Switch all Cue callers off the old requests facade before retiring the Go symbols. Coordinate the separate protected README and design example edits when this lands.
