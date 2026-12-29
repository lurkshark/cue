---
module: cue
phase: applied
run: 20261229T234539-24155c40c265c62062ebe205
---

## Motivation

When OpenRouter refuses an order, the producer sees only a line such as "OpenRouter speech returned HTTP 400." OpenRouter's reply can say what is wrong, such as `input_references accepts at most 3 input_audio parts.` Without it, the producer cannot tell a scene that needs fewer voices from a route that no longer works.

## Interface

- `failure_reason` in the `error` object when `submit` fails.
- `failure_reason` on the job in `show JOB`, `jobs` and every other result that lists the job.

## Added

### CUE-274
When OpenRouter rejects an order and gives a reason, `submit` MUST return it as `error.failure_reason`. It stays apart from Cue's own message and hint, which keep the same meaning. The error code, hold and job status don't depend on it.

### CUE-275
The job MUST keep that reason across restarts and after its charge is settled. `show JOB`, `jobs` and `project.jobs()` report it as `failure_reason`, next to `failure_code` and `http_status`.

### CUE-276
When there is no reason, Cue MUST leave `failure_reason` out. This includes failed jobs from before this change, which stay readable with their other details.

## Modified

## Removed

## Decisions

- provider-reasons: `failure_reason` is the provider's text, not advice from Cue. Help for `jobs` says so.

## Notes

The second half of issue #22. Needs `Failure.Reason` from the `providers` change.

`submissionFailure` and `submitOpenRouter` in `entry` build the error. `FailSubmission` in `project/provider_submission.go` saves the failure to `spend_submission_failures`, and `spendAttemptQuery` reads it. A new nullable column there needs a catalog version increase and an upgrade step in `installCatalogSchema`, as the existing upgrade specs require. Recovery already deletes the failure row, which removes the reason with it.

A prototype with this column passed the existing catalog upgrade evals.
## Provenance

- evals 2026-12-29T23:50:27.145164053Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1636 failing=3 passing=1633
- audit 2026-12-29T23:50:42.93302922Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-29T23:55:43.283236868Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1636 failing=0 passing=1636

## Audit

No findings; checked CUE-274, CUE-275, CUE-276
