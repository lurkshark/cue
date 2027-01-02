---
bases:
    CUE-514: db9ce386
    CUE-581: 7b72e866
module: cue
---

## Motivation

A director should be able to keep live acting and embedded effects while selecting a different provider for ambience, without inventing or versioning a strategy.

## Interface

Add `project.configure_recording(performance=..., effects=..., ambience=..., score=...)` and readable `project.recording` in Starlark. Each argument is a dictionary with `source` and, only for generated roles, `model` and `via`. Return resolved role summaries including supplier, constraints and cost basis. Use the scene plan from requests. A preset replaces all roles and the last complete selection wins until preset retirement. The first configuration after a preset requires all roles and inherits no preset fields. Score supports imported or none until generation is available.

## Added

### new:recording-settings
The first configuration MUST specify all four roles. Later calls replace each named role in full and preserve omitted roles. Read back staged then committed choices without re-resolving defaults. Repeating equivalent settings stages nothing. A new unconfigured project reports None.

### new:role-validation
Performance MUST accept generated or imported. Effects and ambience also accept performance and none. Score has no performance source. Refuse unknown fields, missing or unsupported routes, embedded sounds with Drama or any active use of a disabled role. Identify offending fields and conflicts. Never infer a provider from credentials.

### new:apply-roles
Preview MUST validate the final staged state, including edits removing conflicting cues in the same change. Revalidate active scenes, restorations and linked uses on apply. Missing takes or cast material leave work to do. Reject invalid or stale changes atomically. Persist settings in copies. Advance the project format and reject older formats with `PROJECT_FORMAT` without writes.

## Modified

### CUE-581
Changing recording settings MUST retain scripts, voices, takes, receipts, current selections for surviving jobs and selection history for removed jobs. Preview lists added, removed, changed and reusable jobs, stale approvals and affected timing. Provider changes affect only jobs using the route. Guidance alone changes no request. No provider is contacted.

### CUE-514
Under the consultative policy, editing a scene with a selected take MUST list the producer's choice in `needs`, including script, edit, mix, placements, take, retirement, voices, readings or applicable recording settings. Apply the policy in force at `cue apply` and fail with `RUN_AUTHORITY_REQUIRED` for missing choices.

## Removed

## Removed decisions

- start-over: @spec(CUE-224) New projects write marker format 2 and SQLite catalog format 7. Init creates the catalog before publishing the marker.

- intake-and-strategy: A strategy change must revalidate every active scene script. If one is incompatible, refuse the change and keep the earlier strategy and scripts.

- takes-and-sounds: A strategy change that removes a recording job keeps the take that was selected for it.

## Decisions

- @spec(CUE-224) Init creates the catalog before publishing the marker.

## Notes

Start with Seed on fal, embedded effects, OpenRouter Seed ambience and imported score. Switch only ambience. Exercise stale reads across CLI and MCP, a conflicting restoration and clearing a role's old provider. Until the registry is retired keep existing callers building. For a transition test, supply a full configuration after using a preset and check that only the explicit settings govern.
