---
module: cue
---

## Motivation

Before spending anything, an agent needs to know what there is to record, what it will cost and what stands in the way, for one scene or the whole script. #46 and #62 asked for one answer over all scenes.

## Interface

- `production.compile(scene)` returns the requests, each with `job`, `prompt`, `references`, `digest`, `estimate_micros` and `action`.
- `production.plan(scenes=None)` returns every job once, with totals, blockers and the length of the program.
- `cue export request:DIGEST PATH` writes the complete model input.
- `production.compile` and `production.plan` work on staged edits too. `project.impact()` lists the requests that change.

## Added

### new:was-cue-164
`production.compile` MUST return the same requests as an order for the same project would send, with the model-facing text and the digests of the references. Audio data is left out unless it is exported. Nothing is sent.

### new:was-cue-173
The impact of a change MUST list the jobs whose request changes and those that stay reusable, and the approvals that become stale.

### new:was-cue-277
A job with a reason that stops it, such as a missing reference or too many speaking voices, MUST be `blocked` with that reason and left out of the totals to buy. If its text is complete it still has an estimate. `forecast_micros` MUST add the estimates of all jobs, blocked or not, so that a directed script has a forecast before casting. If a job has none, the forecast is marked as incomplete.

### new:was-cue-336
The plan MUST list each job once with `record`, `duplicate`, `kept`, `import`, `blocked` or `unpriced`. A request that an earlier scene already records is a `duplicate`. A job whose selected take was imported is `kept`, and a layered music cue without a take is `import`. Neither counts in the totals or makes them incomplete. Drafts are `blocked`, and retired scenes are left out.

### new:was-cue-337
The totals MUST count only the jobs to `record`, with the estimate and a suggested reserve. The reserve is 50 percent higher for jobs priced by duration and exact otherwise. If a job has no price or a scene is blocked, the total is marked as incomplete.

### new:was-cue-338
Jobs stopped for one reason MUST share one entry in `blockers`, with the scenes it affects.

### new:was-cue-364
The plan MUST give the program's estimated length and its current length, which uses the recorded length of each scene that has one. A scene whose length is unknown is counted, so that a partial sum isn't taken for the whole.

### new:was-cue-365
The recorded length MUST be the length the scene has in the program, with its edit and placed sounds.

### new:was-cue-163
Changing the strategy MUST keep the script, voices and selected recordings, and list the recording jobs whose request changes in the impact. Changing only guidance affects no job. No provider is contacted.

## Modified

## Removed

## Decisions

- An estimate with unpriced jobs has a known subtotal and no total. Priced jobs still count when another job in the scene is blocked.

- A script forecast excludes casting, tests and retakes, and labels its rates as offline and historical.

- A scene's length comes from its current take, edit and placements, as in the program, and never from an older saved mix.

- An estimate checks the number of voices. The length and size of a fal voice clip are checked before submission, and a failure sends no request and takes no hold.

## Notes

Delete the compiler files in `packages/cue/internal/project` that `requests` replaces.
