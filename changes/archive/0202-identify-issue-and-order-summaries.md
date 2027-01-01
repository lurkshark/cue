---
fixes:
    - CUE-401
    - CUE-405
module: cue
phase: applied
run: 20270101T232133-245a5ca6145ab8922a46d146
---

## Motivation

A script collecting references for the next review gets a take in place of an issue, and nulls for orders and parts. It cannot pass the issue reference to `cue next` or use the returned part identity to reconcile a charge. Default summaries also include long hashes that the script never requested.

## Interface

Use each saved object's own `ref` and `revision` consistently in `report`, `cue eval`, `summary()` and selected columns. An issue identifies itself as `issue:ID` and keeps its evidence source separately addressable. A saved order and its parts use their existing order and part IDs. Preserve the existing `id` fields, state, prices, remedy choices and access to the exact recording evidence.

Leave digests out of default object summaries, including nested parts and generation references. Keep explicit access to the frozen request digest, references and evidence. An estimate without an ID remains unaddressable.

## Added

## Modified

## Removed

## Decisions

Expose an issue's evidence source as `source_ref` and use its saved issue version as its summary revision. An order part uses its parent order's frozen revision.

## Notes

Reproduced at `395386e`. File issue `signal` against `take:duplicate` and prepare a one-part order with a permitted reference. Evaluate each collection with `.summary(fields=["ref", "revision"])`.

| Collection | Observed row |
| --- | --- |
| `project.issues` | `["take:duplicate", null]` |
| `project.orders` | `[null, "revision_…"]` |
| `project.orders[0].parts` | `[null, null]` |

The default issue includes `audio_sha256`. The default order includes `request_digest` and the attachment digest. Compare single objects and collection rows across a restart. Use the returned references in the relevant lookups and verify that `part.request.digest` and `part.request.references` still expose the frozen values.

Fail-first at `2771ca4` with `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 go test ./packages/cue/evals -run 'Test_CUE_(401_(Saved|Unsaved)|405_(IssueSummaryRefs|OrderAndPartSummaryRefs))' -count=1 -v`.

- CUE-401 failed on the issue's evidence ref in place of its own ref, missing order and part refs, and digests in issue and order summaries. The estimate without an ID stayed unaddressable.
- CUE-405 failed on issue rows containing `["take:keeper", null]`, order rows with a null ref, and part rows with two nulls. The evals compare `summary()`, selected columns, `report`, and direct evaluation across processes. The `next` and charge fixtures succeeded separately with known catalog refs.

The missing result behavior can be implemented in the existing disposable `packages/cue/internal/scripthost/issues.go` and `packages/cue/internal/scripthost/orders.go` files.

The focused CUE-401 and CUE-405 evals and `fireweed verify --quick` passed with provider keys unset and CGO disabled. Fireweed reported only case-count warnings.

## Provenance

- evals 2027-01-01T23:28:13.799762744Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1187 failing=12 passing=1175
- audit 2027-01-01T23:28:50.690241768Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T23:33:40.452051186Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1187 failing=0 passing=1187

## Audit

No findings; checked CUE-401, CUE-405
