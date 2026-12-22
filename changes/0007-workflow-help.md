---
module: cue
---

## Motivation

A new director has no transcript or external handbook. Discoverability must begin with the first commands.

## Interface

cue help [TOPIC], cue COMMAND --help, cue --help, cue next, cue status [SCENE].

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 3, 5, 10.

## Added

### new:workflow-help-topics
Root help MUST work without a project, describe discovery and creation and route to supported workflows. Topic and command --help MUST agree, show concrete argument shapes and valid examples and bypass dispatch even inside a broken project. Unknown topics suggest related valid entries.

### new:workflow-help-navigation
Each ready transition through source, interview, adaptation, casting and awaiting a recording MUST return one actionable next_args array, guidance explaining the next decision and actor, and any input placeholders. status MUST show ordered scene readiness and blockers without mutating progress. Additional commands MUST supply help as they land. Until recording import exists, explain the missing recording and offer the supported scene context action.

## Modified

## Removed

## Decisions
