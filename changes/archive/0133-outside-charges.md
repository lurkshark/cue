---
module: cue
phase: applied
run: 20261230T002422-d9a329515f9024ed1e220405
---

## Motivation

In a recent production, 28 requests that cost money were made to OpenRouter outside Cue and the recordings were then imported. The producer had set a limit, but the budget showed nothing spent and almost all of it still available. The next order Cue approved would have been checked against that wrong number.

## Interface

- `charge --external PROVIDER GENERATION_ID MICROS --reason TEXT` records what an order placed outside Cue cost. `PROVIDER` is `openrouter` or `fal`. For fal, the generation ID is its request ID.
- `external_micros` in every budget result.
- `external_charges` in `jobs` and in the billing part of `check program --audit`.

## Added

### CUE-287
`charge --external` MUST add the reported amount to the project's confirmed spending. It returns the recorded charge and the resulting budget, and needs no recording, quote, grant or existing budget. It contacts no provider and leaves the content revision unchanged. Zero is a valid amount.

### CUE-288
Each provider and generation ID MUST count once, across restarts and concurrent commands. Reporting it again with the same amount succeeds, adds nothing and returns the charge with its first reason. A different amount fails with `CHARGE_CONFLICT`, and the first charge stays.

### CUE-289
When the generation ID belongs to one of the project's own jobs, `charge --external` MUST fail with `CHARGE_BELONGS_TO_JOB`, name the job and record nothing. This applies whether or not that job is settled. The hint leads to that job and its normal settlement.

### CUE-290
`confirmed_micros` MUST include outside charges, and `external_micros` gives their part of it. `budget`, `next`, `status`, `project.budget()`, the delivery audit, new grants and `submit` all use this total. With a limit of 4,000,000, outside charges of 2,668,600 and one hold of 39,375, 1,292,025 is available. Outside charges have no hold and don't add to `overrun_micros`. When they pass the limit, nothing is available.

### CUE-291
`jobs` and the delivery audit MUST list each outside charge in `external_charges` with its `provider`, `generation_id`, `charge_micros` and `reason`, in the order recorded. They are not jobs, so `jobs` entries, pending counts and `sync-cost --pending` don't include them.

### CUE-292
Recording an outside charge MUST NOT create a grant, a receipt or permission for any order. Importing a take or a receipt still records no charge.

## Modified

## Removed

## Decisions

- outside-charges: The amount is what the caller reports after checking with the provider. Cue does not look it up.
- outside-charges: A saved copy doesn't inherit outside charges, just as it doesn't inherit other spending.

## Notes

Part of issue #23. Its reservation workflow for planned outside orders is left out, because it would make buying outside Cue a supported route. A list format for many charges is also left out. The 28 charges take 28 commands, and any of them can be repeated safely.

If Cue lost the response to its own order, the job has no generation ID and Cue cannot match it. Help for `charge` should say to settle that job with `charge JOB` instead.

`spendBudget` in `project/spend_budget.go` is the only place that adds up spending, so grants, `submit` and the summaries follow from it. `productionBilling` in `entry/resume.go` hides billing when there is no limit and no job, so it must also check for outside charges. The new table needs a catalog version increase, after the one in the `provider-reasons` change. The list of tables to copy in `save_catalog.go` already leaves spending out.

A prototype gave the numbers above and passed the existing evals.
## Provenance

- evals 2026-12-30T00:28:59.692175878Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1653 failing=7 passing=1646
- audit 2026-12-30T00:29:19.044403144Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-30T00:34:01.503162485Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1653 failing=0 passing=1653

## Audit

No findings; checked CUE-287, CUE-288, CUE-289, CUE-290, CUE-291, CUE-292
