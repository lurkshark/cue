---
bases:
    CUE-019: d66f61a2
    CUE-023: 0e296f0f
    CUE-049: 23a49e7b
module: cue
phase: applied
run: 20261222T044118-498f31dcdde4af877a664522
---

## Motivation

The returning Weather director checked the entire edit, yet next still asked them to start over on the raw take. Lead with the edit and explicitly separate the unchanged raw coverage clock.

## Interface

Use cue.Run. Keep top-level coverage, heard_frames, ref, sha256, frames and sample_rate_hz about raw audio. Edit frames use 48000 Hz.

## Added

## Modified

### CUE-019
`cue import take PATH` MUST store the caller-relative recording independently, returning exit 0, project, new revision, ref take:performance, origin external and all probe fields. Before notes, next MUST include project, revision, ref, sha256, scene_id, ordered cue_ids, coverage unknown and next_args ["review","take:performance","0","END","--out","PATH"] with END capped at ten seconds, stage review. With an active edit instead use stage edit, edit_frames and raw_next_args for that raw page.

### CUE-023
For reported ranges next MUST return heard_frames counting the union once, coverage partial and review next_args from the earliest gap to the next covered frame, ten seconds or EOF, whichever comes first. Full coverage gives coverage complete, no next_args and guidance separating approval. With active edit use raw_next_args instead for raw gaps only, reserving next_args for the edit. Retrieval MUST leave reported progress unchanged.

### CUE-049
verify MUST reject wrong active ID or revision as STALE_PROJECT, empty or out-of-bounds output range as INVALID_RANGE, blank note or unknown result as INVALID_VERIFICATION. Preserve next and checks on failure and raw coverage on success. Brief changes reset verification to pending, keeping history. Help distinguishes listening before verification from approval. With active edit, next MUST give edit guidance and next_args ["show",ID] after pass or fail, ["review","edit","--out","PATH"] while pending.

## Removed

## Decisions
## Audit

No findings; checked CUE-019, CUE-023, CUE-049
## Provenance

- evals 2026-12-22T04:41:40.097016Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=54 failing=3 passing=51
- audit 2026-12-22T04:42:08.200685Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T04:42:33.107651Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=54 failing=0 passing=54

