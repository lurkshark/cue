---
audit_rounds: 1
bases:
    CUE-528: "82160963"
module: cue
phase: applied
run: 20270102T020610-637928aea61d3ae95ab8b68e
---

## Motivation

A producer working under the consultative policy agrees to repair a 20 ms click. Cue then lets the same script cut the scene from 1,000 ms to 40 ms without asking again. The producer's choice has to mean the repair that was described to them.

## Interface

The choice of `edit` on an issue covers the passage the producer was told about, with a little room for fades. A change that alters more lists the producer's choice in `needs`, like any other edit of a recorded scene, and the issue's own repair can still go ahead in a change of its own.

The impact names the ranges outside the passage that need the choice.

## Added

## Modified

### CUE-528
A producer's choice on an issue MUST also cover the edit that carries it out, or for `regenerate`, selecting the new take and going back to the old one. An edit is covered where it changes audio within the issue's range or up to 250 ms on either side. Audio after it may move. Anything else that the change edits needs its own choice, even as part of the same operation.

## Removed

## Decisions

- @spec(CUE-528) A repair can change audio up to 250 ms before and after the issue's range. That leaves room for a fade or a cleaner cut and stays too short to rewrite a neighboring line.

## Notes

Reproduced at `395386e` under the consultative policy. File an issue on 20 ms of a 1,000 ms performance, have the producer choose `edit`, and set an edit with `issue=` that keeps only 40 ms. The change has no `needs` and applies.

`soundRemedyMatches` in `packages/cue/internal/project/script_issue_changes.go` accepts any operation that touches the issue's range. `checkSoundIssues` then marks the whole scene as covered, and `applyIssueCoverage` in `editorial_scope.go` removes the need for a choice. The existing eval for CUE-528 only tries a second, separate operation.

Cover a cut inside the range that moves later audio, a fade that ends just inside and just outside the 250 ms, a level change of a sound that plays well beyond the issue, and an issue that spans the whole scene. `regenerate` and the delegated policy stay as they are.

- Focused fail-first command was `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_528_' -count=1 -v`. The oversized trim, fade ending 251 ms beyond the issue, and long placement gain all omitted the producer choice and uncovered ranges, then applied without authority. The local ripple cut, fades ending 249 and 250 ms beyond the issue, whole-scene issue, delegated trim, and existing `regenerate` and separate-operation cases passed.
- The implementation can change repair coverage in `packages/cue/internal/project/script_issue_changes.go` and `editorial_scope.go`, preview impact in `impact.go` and `change_run.go`, and apply checks in `saved_changes.go`. The retained `cue.RunWith` facade provides fail-first evidence without a stub.
- The audit correction adds fades beginning 249, 250 and 251 ms before the issue and ending at its end. The focused fail-first command above confirmed the 249 and 250 ms fades applied without another producer choice and preserved samples outside the fade. The 251 ms fade omitted the choice and the uncovered 149–150 ms range, then applied without authority. The existing fail-first cases still failed as expected.
- Preview and apply now check producer repair coverage against the cited scene passage. They compare audio descriptions without decoding samples and account for a tail shifted by a local ripple edit. Preview impact reports the scene and uncovered frame and millisecond ranges when a producer choice is needed.
- Offline CGO-disabled evals for CUE-525 and CUE-527 through CUE-529 passed, including both fade boundaries, the local ripple cut, the oversized trim, the placement level change, and regeneration.
- `fireweed verify --quick` passed in the implementation phase with case-count warnings.

## Provenance

- evals 2027-01-02T02:11:18.119226155Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1256 failing=5 passing=1251
- audit 2027-01-02T02:12:19.135351023Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-02T02:15:45.330840447Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1260 failing=7 passing=1253
- audit 2027-01-02T02:16:22.361855967Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T02:24:54.218456537Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1260 failing=0 passing=1260

## Audit

No findings; checked CUE-528
