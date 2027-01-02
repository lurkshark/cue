---
bases:
    REQ-006: df2da3f4
    REQ-007: 44b1998e
    REQ-008: 7ac7a054
    REQ-009: 576b70cb
    REQ-011: 046c8ac3
    REQ-012: ec6ebbb6
    REQ-013: 19ba6a7c
module: requests
---

## Motivation

A director needs to revise a separately recorded rain bed without paying for another performance or changing the actors’ direction.

## Interface

Compile a planned scene with cast and readings through the public requests facade. Return blocked and sendable requests in job order. Keep the old caller surface buildable during the transition. Resolve adapters from the plan, with no caller-authored templates on this path.

## Added

### new:omit-imports
Compilation MUST omit imported jobs and score, even when a matching provider exists elsewhere. A missing required cast reference or Fish ID blocks only its performance and names the voice. Keep complete text and any computable estimate for blocked jobs.

### new:casting-route
For auditions and line tests the configured compiler MUST use the first generated Seed route in performance, effects, ambience order, falling back to OpenRouter Seed. Keep the isolated line free of scene sounds. Only a line test uses the permitted reference.

### new:fal-clip-limits
For fal Seed, compilation MUST flag a generation reference outside 2–30 seconds or a WAV over 15,000,000 bytes when that information is available. Identify the voice and limit. Block only the dependent request, keeping its estimate. Do not apply fal limits to OpenRouter.

## Modified

### REQ-006
A generated Seed performance MUST contain the cast, every directed line once in order and a timeline in seconds of just its embedded effects, ambience and pauses. Apply foreground ordering to these inputs after filtering. Include no score cues. Exclude unsolicited music.

### REQ-007
Drama MUST receive only ordered directed voice and text pairs, one Fish ID per speaking voice. For any performance source, issue one isolated request per generated effect or ambience with its own description and duration, without cast attachments.

### REQ-008
Each speaker in a Seed performance MUST have one slot in first-speaking order for its permitted generation clip, even when all sounds are separate. Name a missing reference and block the request while keeping its text and estimate. Never attach listening samples.

### REQ-009
A Seed performance exceeding three speaking voices on OpenRouter or six on fal MUST be blocked with limit, count, voices and estimate, independently of sound routes. Drama has no such limit. Never drop or merge speakers.

### REQ-011
A changed sound description MUST affect only its owner's request. Moving a sound between embedded and independent changes the performance inputs and adds or removes the independent job. Speech changes preserve independent sound digests. A reading with unchanged spoken text changes nothing.

### REQ-012
Seed MUST estimate 2,500 micros per second. Count 500 ms per spoken word, 1,000 ms per line and only owned pauses and effects, extending to the latest owned timed end if later. Price a separate sound by its requested duration alone.

### REQ-013
Drama MUST estimate 10 micros per UTF-8 byte of directed text, including acting tags, independently of sound configuration. Every price rounds up to a whole micro and states its basis.

## Removed

## Removed decisions

- compile-requests: Layered compilation returns the performance first, followed by sound jobs in cue order for cue kinds with a configured route.

- compile-requests: Casting uses the pinned Seed route when available. Layered strategies use their Seed effects or ambience route, and casting otherwise uses the bundled OpenRouter Seed route.

## Decisions

## Notes

Compare exact prompts, reference order, blockers and prices for the four former preset combinations and the hybrid. Check both duration boundaries and the first excess byte. Match existing acting and pronunciation fixtures. Put a long isolated cue before an earlier embedded event. Compare prompt, duration, attachment order and digest with that isolated cue absent. Check that moving only the isolated cue leaves the performance alone.
