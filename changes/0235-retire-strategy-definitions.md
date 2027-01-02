---
bases:
    REQ-014: d61da7d9
module: requests
---

## Motivation

With Cue callers using role plans, exposing four presets and caller-supplied prompt templates still lets a client construct a different request for the same role configuration.

## Interface

Retire the exported versioned strategy catalog, definition validator and template-driven entry points after Cue has adopted the configuration API. Keep the public planner, scene and line compilers. Update module evals to exercise provider combinations through these functions.

## Added

### new:resolved-identity
A caller MUST be able to inspect the resolved provider, supplier where applicable, adapter and model for each generated job before supplying cast material. The resulting request must match that inspection. Distinguish an unsupported route from a missing reference without attempting generation.

## Modified

### REQ-014
Configuration validation MUST reject a preset ID, incompatible provider fields and any supplied adapter, supplier, guidance or template override with the offending role and field. Use adapter-owned prompts. Keep the supplier in the digest and editorial guidance out of model input. Return the same inputs on repeated calls without retaining caller mutations.

## Removed

## Removed decisions

- compile-requests: Built-in OpenRouter Seed strategies ask for the supplier `seed`. An isolated request for one line, used for auditions and tests, contains no scene sounds and no other prose.

- compile-requests: The supplier is part of each request digest. Correct a supplier in a new strategy version, because changing it in place would mark finished recordings as changed.

- compile-requests: A Drama template receives bracketed card direction and bracketed whole-turn delivery. For inline delivery, the reading carries the acting tags and the delivery field is empty.

## Decisions

- @spec(REQ-007) The Drama adapter brackets card direction and whole-turn delivery. Inline delivery stays in the reading with its acting tags and an empty delivery field.

## Notes

Confirm Cue has no remaining imports of retired symbols before removing them. Use typed inspection and incompatible role values to demonstrate failure without relying on a build failure. Preserve digest sensitivity to supplier under REQ-010.
