---
fixes:
    - CUE-529
    - CUE-561
module: cue
phase: impl
run: 20270102T025411-437ec6b99425ffbc547eb5d2
---

## Motivation

A producer reports that a passage in the finished program is too loud, and the repair is checked and closed. Later someone changes the same passage again. Cue keeps the issue closed and lets the program be published without anyone listening to that passage again.

## Interface

An issue reported on the program follows the same rule as one reported on a scene. When its audio changes after it was closed, it asks for a new check and gives the range on the program's clock. Until then the program can't be published, and `cue next` leads to the check.

This covers every way of changing what the program plays there, including scene edits, gaps, overlaps, program sounds, order and delivery settings. An issue whose passage only moves stays closed.

## Added

## Modified

## Removed

## Decisions

## Notes

`checkProgramIssues` in `packages/cue/internal/project/script_program_store.go` skips every issue that has been verified.

File an issue on a program range, choose `edit`, apply the repair, verify it with a pass, and then change the same passage again through each of the routes above. Then try `project.publish`. As controls, change a passage elsewhere, and insert a scene earlier so that the passage only moves.

Offline fail-first verification used `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 go test ./packages/cue/evals -count=1 -run 'Test_CUE_529_|Test_CUE_561_|Test_CUE_533_ChangingGapOrOrderUnderOpenProgramIssueRequiresRemedy' -v`. For CUE-529, the baseline kept the issue closed after each of the six audible changes and after a later edit to the relocated passage. An unrelated edit, an inaudible delivery ceiling, and the insertion that only moved the passage all preserved closure as expected. For CUE-561, the baseline staged publication of the current stored master with all scene approvals current instead of returning `PUBLICATION_BLOCKED`. The existing scene recheck, open program issue overlap and publication evals passed.

The implementation can update program issue tracking in `packages/cue/internal/project/script_program_store.go`, `script_program_coverage.go`, and `script_issue_results.go`, and check guidance and publication in `work_guidance.go` and `delivery.go` in the same directory.
## Provenance

- evals 2027-01-02T03:00:41.246524096Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1296 failing=9 passing=1287
- audit 2027-01-02T03:01:31.481633355Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0

## Audit

No findings; checked CUE-529, CUE-561
