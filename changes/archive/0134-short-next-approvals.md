---
module: cue
phase: applied
run: 20261230T003409-e05d6eae3df1542823b1503d
---

## Motivation

In a 23-scene production, the director ran `cue next` often and cut the output with `head -c`, which can break the JSON and drop the warning or the next step. In a test project of that size, `next` returned 13.5 KB, and 93% of it was the list of approvals. It had an entry for every script, take and scene, although `next` recommends only one step.

## Interface

- `approvals` in `next` holds at most 10 entries.
- `approval_summary` in `next`, with `total`, `omitted`, `states` and, when entries are left out, `show_args`.

`status`, `status SCENE`, `context`, the delivery audit and hosted queries keep their full lists.

## Added

### CUE-293
When there are more than 10 approvals, `next` MUST return 10 of them in `approvals`. With 10 or fewer, it returns all of them in the same order as `status`. Each entry has the same fields as in `status`.

### CUE-294
When there are approvals, `approval_summary` MUST give their `total`, how many were `omitted`, and the number in each state under `states`. The counts cover the full list. When any are omitted, `show_args` is a command that returns the full list for the same project.

### CUE-295
When `next` leaves approvals out, it MUST choose in this order: the one its own `next_args` leads to, requested revisions, approvals that have gone stale, pending ones that can be decided now, pending ones that are blocked, then approved ones. Within each group they keep the order from `status`.

### CUE-296
Leaving approvals out MUST NOT change anything else in `next`, including `next_args`, `actor`, `reason`, `open_categories`, billing, open issues and the playable delivery.

## Modified

## Removed

## Decisions

- short-next-approvals: This changes the default output of `next` instead of adding a compact option, because an agent that doesn't know about the option would keep cutting the output.

## Notes

Part of issue #40, which asks for a compact mode for `status`, `next`, `jobs` and program checks and for the default output to stay compatible. Projects with 10 or fewer approvals see only the new summary. Larger ones get fewer entries in `next`, and `status` still has everything.

`resumeProduction` in `entry/resume.go` copies the list from `state.Approvals`. `approvalAction` must keep reading the full list.

In a prototype, `next` for the 23-scene project fell from 13,512 to 2,431 bytes. The existing evals passed.
## Provenance

- evals 2026-12-30T00:40:02.504583891Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1657 failing=4 passing=1653
- audit 2026-12-30T00:40:30.133409581Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-30T00:45:06.230297039Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1657 failing=0 passing=1657

## Audit

No findings; checked CUE-293, CUE-294, CUE-295, CUE-296
