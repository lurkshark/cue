---
module: cue
phase: applied
run: 20261223T092127-ccce2a4a8e64cd2d859bab61
---

## Motivation

Tower needed a separately authorized retake with a revised prompt. The earlier recording was still artistically valuable.

## Interface

Use issue resolution, updated scene, quote, grant, submit, takes, compare, selection and verification. Test a simulated production across fresh processes.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### CUE-205
A regeneration task MUST link prior recording, issue, decision version, revised request, applicable grant and delivered alternative. Reject unchanged duplicate orders, unrelated grants or an agent authorizing extra spending under delegated policy. Preserve the prior reading by name before the revised request changes selection.

### CUE-206
On replacement arrival next MUST offer both actual takes and an explicit comparison action with independent windows. Allow keeping either after review. Require verification against the adopted recording or a documented acceptance decision. Display the confirmed incremental cost and preserve discarded media for extraction.

## Modified

## Removed

## Decisions

- `next` exposes the active regeneration under `regeneration`. Issue detail uses the same object to link the bare `issue` ID, the `issue_version` of the regeneration choice, `prior_take`, and, as they become available, `request_digest`, `grant`, and `replacement_take`. `incremental_cost_micros` is the confirmed charge for the retake alone, including an explicit zero after a zero settlement.
- Once the alternative arrives, `next_args` opens `takes SCENE --compare` with independently bounded prior and replacement windows in that order. After the comparison, a reported producer `decide issue:ID accept` at the current issue version can supersede the regeneration choice and retain the prior selection, with its own rationale and recheck.
- Cue binds a new grant to the active regeneration choice when the grant is issued. Under delegated policy, the producer can confirm an agent's preparatory choice at its current version while retaining the original request as the baseline.
- The comparison previews up to 3,500 ms of the cited passage. The replacement excerpt starts at the corresponding elapsed time when it fits and moves earlier as needed on a shorter recording.

## Notes

- The evals use public commands to build and fund an integrated production, replay the original order, revise delivery direction, and settle both orders. Provider requests use `RunWith` with simulated credentials and intercepted transport. Fresh test processes reopen the catalog, comparison, selection, and verification through the same public boundary. The offline relay MP3 is read before fixture setup changes the working directory.
- The focused CGO-disabled run compiled and reached both missing behaviors. CUE-205 found no durable regeneration task in `next` or issue detail. CUE-206 found that the handoff still opened scene context after delivery, verification refused the adopted retake, and the producer could not record acceptance of the original. Existing grant-scope, producer-authority, replay, independent-window WAV export, and extraction checks ran through valid fixture state.
- CUE-205 can extend the implementation-writable issue and submission paths in `packages/cue/internal/project/{issue_resolution,provider_submission,provider_delivery}.go` and receipt adapters in `packages/cue/internal/entry/{issues,provider_submission}.go`. CUE-206 can build on `internal/entry/{issues,takes}.go` and `internal/project/{performances,recording_switch,issue_verification,spend_settlement}.go`. The existing retained Go boundary supports the required operations without a stub.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify replacement-loop` passed the evals phase under the ordinary `TMPDIR`. The final JSON verification confirmed one expected CUE-205 failure and three expected CUE-206 failures, including the comparison test and its two selection subtests. The only warnings were the existing B02 case counts for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117. The focused saved-copy spending, casting, editorial authority, take switching and comparison, and extraction regressions passed.
- The first implementation verification caught a CUE-064 regression for an agent's preparatory regeneration choice. The paid-order guard now requires the producer's choice under delegated policy and preserves the existing ability to prepare a local remedy. The focused CUE-062–064, CUE-066–069, CUE-148, CUE-179, CUE-180, CUE-189, CUE-190, CUE-194, CUE-199, and CUE-205–206 cases passed after the correction.
- An offline command probe with an imported reading verified the revised fingerprint before grant issuance, denied the grant until the producer confirmed the preparatory choice, and reopened the exact grant and decision version in both issue detail and `next` without creating any attempt or hold.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify replacement-loop` passed in the implementation phase under the ordinary `TMPDIR`. The only diagnostics were the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117. Provider delivery and billing verification used offline media, simulated credentials, and intercepted transport.
## Audit

No findings; checked CUE-205, CUE-206
## Provenance

- evals 2026-12-23T09:33:51.665513Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1340 failing=4 passing=1336
- audit 2026-12-23T09:34:18.119682Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T09:47:14.313715Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1340 failing=0 passing=1340

