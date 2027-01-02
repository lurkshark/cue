---
module: requests
---

## Motivation

The director wants the door slam in the actors' performance and a replaceable rain bed. A list of generation requests alone loses the rain when it will come from a file.

## Interface

Expose a pure scene plan through `requests/api.go`. Accept settings for performance, effects, ambience and score. Each setting has a source and, only for generation, a model and provider. Expose typed jobs and cue ownership independently of compilation. Retain existing entry points until their callers switch.

## Added

### new:role-sources
The planner MUST accept generated or imported performance, and performance, generated, imported or none for each of effects and ambience. Score accepts imported or none and can use a supported music route once available. Reject missing roles, unknown fields, a route on a non-generating role or a cue for a disabled role, identifying the field and any affected cue.

### new:performance-owner
Each plan MUST start with `performance` for all dialogue and only the effects and ambience assigned to it. Return included cue IDs in script order. Seed and supplied performances own pauses. Drama leaves pauses to assembly. Name the owner of every cue, including music reserved for the separate score.

### new:independent-jobs
The planner MUST list separate effects and ambience once per cue in script order after the performance, including imports. Key each job by scene and cue ID. Return kind and source. Reject duplicate IDs and the reserved sound ID `performance`. Report music links as score uses and unlinked music as import requirements, never as scene generation jobs.

### new:compatible-routes
A generated performance MUST use Seed on OpenRouter or fal, or Drama on OpenRouter. Reject embedded effects or ambience with Drama. Generated effects and ambience each require Seed on their own chosen provider. Resolve suppliers to `seed`, `bytedance` and `fish-audio` for OpenRouter Seed, fal Seed and Drama respectively. Identify incompatible fields without choosing another route.

### new:validate-before-filtering
The planner MUST validate IDs, kinds, descriptions, durations and starts across the whole script, including imported sounds and score. Identify invalid cues. Apply adapter-specific timing and generation limits only to the inputs of the job that owns them.

## Modified

## Removed

## Decisions

## Notes

Exercise combinations of one imported and one embedded category in both orders, an entirely imported scene, provider mismatches and a scene containing only dialogue. Use the provider model constants. No project or network is needed.
