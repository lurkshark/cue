---
audit_rounds: 1
module: cue
phase: applied
run: 20270101T090635-2b1e729b8055f404a439c1d7
---

## Motivation

Before spending anything, an agent needs to know what there is to record, what it will cost and what stands in the way, for one scene or the whole script. #46 and #62 asked for one answer over all scenes.

## Interface

- `production.compile(scene)` returns the requests, each with `job`, `prompt`, `references`, `digest`, `estimate_micros` and `action`.
- `production.plan(scenes=None)` returns every job once, with totals, blockers and the length of the program.
- `cue export request:DIGEST PATH` writes the complete model input.
- `production.compile` and `production.plan` work on staged edits too. `project.impact()` lists the requests that change.

## Added

### CUE-573
`production.compile` MUST return the same requests as an order for the same project would send, with the model-facing text and the digests of the references. Audio data is left out unless it is exported. Nothing is sent.

### CUE-574
The impact of a change MUST list the jobs whose request changes and those that stay reusable, and the approvals that become stale.

### CUE-575
A job with a reason that stops it, such as a missing reference or too many speaking voices, MUST be `blocked` with that reason and left out of the totals to buy. If its text is complete it still has an estimate. `forecast_micros` MUST add the estimates of all jobs, blocked or not, so that a directed script has a forecast before casting. If a job has none, the forecast is marked as incomplete.

### CUE-576
The plan MUST list each job once with `record`, `duplicate`, `kept`, `import`, `blocked` or `unpriced`. A request that an earlier scene already records is a `duplicate`. A job whose selected take was imported is `kept`, and a layered music cue without a take is `import`. Neither counts in the totals or makes them incomplete. Drafts are `blocked`, and retired scenes are left out.

### CUE-577
The totals MUST count only the jobs to `record`, with the estimate and a suggested reserve. The reserve is 50 percent higher for jobs priced by duration and exact otherwise. If a job has no price or a scene is blocked, the total is marked as incomplete.

### CUE-578
Jobs stopped for one reason MUST share one entry in `blockers`, with the scenes it affects.

### CUE-579
The plan MUST give the program's estimated length and its current length, which uses the recorded length of each scene that has one. A scene whose length is unknown is counted, so that a partial sum isn't taken for the whole.

### CUE-580
The recorded length MUST be the length the scene has in the program, with its edit and placed sounds.

### CUE-581
Changing the strategy MUST keep the script, voices and selected recordings, and list the recording jobs whose request changes in the impact. Changing only guidance affects no job. No provider is contacted.

## Modified

## Removed

## Decisions

- An estimate with unpriced jobs has a known subtotal and no total. Priced jobs still count when another job in the scene is blocked.

- A script forecast excludes casting, tests and retakes, and labels its rates as offline and historical.

- A scene's length comes from its current take, edit and placements, as in the program, and never from an older saved mix.

- An estimate checks the number of voices. The length and size of a fal voice clip are checked before submission, and a failure sends no request and takes no hold.

- An explicit scene selection plans the selected scenes in program order. Export looks up a digest against committed, active scenes and uses the current permissions.

## Notes

Delete the compiler files in `packages/cue/internal/project` that `requests` replaces.

The plan groups jobs under `scenes[].jobs` using the scene reference in `scene`. Each job reports its `job`, `action`, and when available its `digest`, `reason`, `estimate_micros`, and `reserve_micros`. The purchase subtotal is `new_estimate_micros` and its reserve is `new_reserve_micros`. The plan flags incomplete purchase pricing with `incomplete` and omits `total_micros` if any job is unpriced. The forecast uses `forecast_micros` and `forecast_incomplete` and describes the rates and excluded work in `rate_preset` and `exclusions`. A blocker reports its reason and affected scene references. Scene lengths appear as `estimated_ms` and `recorded_ms`, and the aggregate `runtime` gives `estimated_ms`, `current_ms`, and `unknown_scenes`.

Request impact extends the existing `recordings` and `stale_decisions` fields with `reusable_requests`. A changed recording entry identifies its scene and job and the prior and new request digests. A reusable request entry identifies its scene and job. Default compiled request summaries continue to omit prompt and digest under CUE-401. The CUE-567 helper explicitly reads those fields when it checks that listening samples leave them unchanged.

The targeted CGO-disabled run on the baseline built successfully and recorded fail-first coverage for CUE-573 through CUE-581 with the `production` namespace absent. Fixture checks confirmed the CUE-401 scene is ready and the requests module retains its prompt and digest with a missing reference. They also confirmed the published price fixture, the approval transitions after a line edit, and the current program checks for the integrated and layered 580 ms scenes despite their old 600 ms renders. The existing strategy voice limit rejects the four-voice fixture during authoring if it is reached before planning. CUE-575 exercises that limit as a priced planning blocker.

`Test_CUE_573_ExportAgreesWithAnOfflineOrder` uses the existing help guards for `orders-and-grants` and `submit-orders`. Its active companion checks the exported prompt, model, supplier and exact reference bytes with a transport that fails on any provider call. The reference setter already accepts only complete 2–30 second audio and prepares stereo PCM16 WAV, so ordinary public setup cannot install an oversized or out-of-range permitted clip. PRV-003 exercises those fal body limits at the public providers boundary. The submit-orders implementation must run that validation before making a hold or sending the request.

Implementation can add the script operations and their help in `packages/cue/internal/scripthost`, implement request-digest export in `packages/cue/internal/project` behind the existing export command, and use that project package for the working-copy planner, length calculation, and impact diff. These are disposable paths, so the evals need no frozen interface stub.

The audit correction checks exact reusable request membership for the staged line edit and strategy switch. The full two-scene plan now checks a forecast of 2,870 micros, a purchase subtotal and total of 1,410 micros, and a reserve of 1,910 micros. The offline requests compiler confirmed the fixture's dialogue estimates of 460 and 410 micros, the matching bell request digests at 1,000 micros per scene, and the absence of a music request. The targeted CGO-disabled run built and failed at the missing `production` namespace for every ID from CUE-573 through CUE-581. The future order parity case retained its existing prerequisite skip.
Implementation uses the shared requests compiler for scene inputs and the provider encoder for export. Working-copy plans read the current scene program's frame counts, and working-copy impacts compare request digests and approval inputs. The previous scene prompt compilers were removed. A pending generation replacement or withdrawal prevents the working-copy request from carrying the old clip until the permission decision takes effect.

The focused CGO-disabled Cue evals passed for CUE-573 through CUE-581, CUE-401, CUE-420 and CUE-567 through CUE-572. All matched request compiler evals and PRV-003 also passed. The export passed against the injected transport that rejects any provider call. The future order parity case kept its prerequisite skip. No real provider credentials or requests were used.

## Provenance

- evals 2027-01-01T09:17:40.251224581Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=838 failing=14 passing=818
- audit 2027-01-01T09:18:32.012107641Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-01T09:23:33.12645317Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=838 failing=14 passing=818
- audit 2027-01-01T09:23:57.98268421Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T09:36:35.344118528Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=840 failing=0 passing=836

## Audit

No findings; checked CUE-573, CUE-574, CUE-575, CUE-576, CUE-577, CUE-578, CUE-579, CUE-580, CUE-581
