---
fixes:
    - CUE-529
    - CUE-561
module: cue
phase: applied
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

Use an enclosing placement or the reported chapter to locate a passage that moves and changes in the same edit. For a passage spanning contributions with no single anchor, use its prior program range unless the entire passage matches at a new position.

## Notes

`checkProgramIssues` in `packages/cue/internal/project/script_program_store.go` skips every issue that has been verified.

File an issue on a program range, choose `edit`, apply the repair, verify it with a pass, and then change the same passage again through each of the routes above. Then try `project.publish`. As controls, change a passage elsewhere, and insert a scene earlier so that the passage only moves.

Offline fail-first verification used `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 go test ./packages/cue/evals -count=1 -run 'Test_CUE_529_|Test_CUE_561_|Test_CUE_533_ChangingGapOrOrderUnderOpenProgramIssueRequiresRemedy' -v`. For CUE-529, the baseline kept the issue closed after each of the six audible changes and after a later edit to the relocated passage. An unrelated edit, an inaudible delivery ceiling, and the insertion that only moved the passage all preserved closure as expected. For CUE-561, the baseline staged publication of the current stored master with all scene approvals current instead of returning `PUBLICATION_BLOCKED`. The existing scene recheck, open program issue overlap and publication evals passed.

The implementation can update program issue tracking in `packages/cue/internal/project/script_program_store.go`, `script_program_coverage.go`, and `script_issue_results.go`, and check guidance and publication in `work_guidance.go` and `delivery.go` in the same directory.

Implementation records the checked passage's new location in the issue history, preserving earlier passes. It checks the bounded stereo audio when signal descriptions are inconclusive and applies the program's delivery processing before that comparison. The applied change guides the reopened issue's program-clock check, and publication waits for the new pass.

The offline CUE-529, CUE-561, CUE-533, CUE-636, and CUE-643 evals passed. This covers every supplied change route, unchanged audio, relocation, a second pass and publication, open-issue attribution, and the existing guidance order.

Temporary checks through the public command API passed for a relocated passage spanning a chapter join, exact gain-adjusted playback from `cue next`, and guidance to the retained loudness master.

Offline `fireweed verify --quick` passed with case-count warnings.
## Provenance

- evals 2027-01-02T03:00:41.246524096Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1296 failing=9 passing=1287
- audit 2027-01-02T03:01:31.481633355Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T03:14:31.456525923Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1296 failing=0 passing=1296

## Audit

No findings; checked CUE-529, CUE-561
