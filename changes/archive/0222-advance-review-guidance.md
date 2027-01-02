---
fixes:
    - CUE-636
    - CUE-642
module: cue
phase: applied
run: 20270102T055747-96744d323b0c5d3c2dc3e3c8
---

## Motivation

An agent listens to a repaired passage, reports what it heard, and asks for the next task. Cue answers with the same passage again. An overloaded scene, a comparison of two takes and the agent's own request for a revision lead to similar loops, and a scheduled agent can spend a whole session in one.

## Interface

Each of these tasks moves on once its step is done:

| Situation | Next task |
| --- | --- |
| The passage an issue waits for was heard after the repair | `issue.verify` with that audio and range, and `result` and `reason` in `fill` |
| Both takes for an issue were heard at its passage | `scene.select_take` with the two takes to choose from |
| A scene or the program overloads | A script that lowers the level, with the position and the reduction that fits |
| The agent asked for a revision of something | A script that reads the decision and edits that target, ranked with approvals |

The suggested script works once `fill` is filled in, like every other answer.

## Added

### CUE-682
When the passage that an issue waits for has a heard report, `cue next` MUST lead to recording the result with `issue.verify`. When both takes of a retake were heard at that passage, it leads to selecting one of them with `issue=`. It never asks for the same listening again.

### CUE-683
When a scene's mix or the program exceeds full scale, `cue next` MUST lead to lowering it, with the position and the reduction that would fit, before any task that listens to, renders or approves that audio.

### CUE-684
A `revise` by the agent MUST appear in `cue next` as work on that target until the target changes or is approved. It ranks with the approvals, below a producer's `revise`.

## Modified

## Removed

## Decisions

## Notes

At `395386e`, in `packages/cue/internal/project/work_guidance.go`:

- `issueWorkStep` returns the same `listen` script for the state `verify`, and the same comparison for a retake, whatever has been heard.
- `unheardTasks` suggests `cue listen` for a mix that fails with `MIX_OVERLOAD`, so the passage can never be heard.
- `approvalSteps` skips a target with a requested revision, and nothing else picks up the agent's own. The answer is then a general look at the approvals.

CUE-525 says which audio and range `issue.verify` accepts. Follow each route with the printed commands in new processes, until the issue is closed or the scene is approved. Check partial hearing, which still asks for the remaining range, and hearing only one of the two takes. Finding an overload may not make `cue next` decode a long project each time, so use the stored measurement where there is one.

Two neighboring problems have their own changes: `refresh-choice-guidance` for a producer's choice that was already made, and `recover-selected-takes` for a damaged selection.

After independent review, restored the audited evals and corrected `applyGuidanceInNewProcess` to pass `--reason` before the reason text, as CUE-389 requires. The existing CUE-389 evals passed offline.

Focused offline evals at `be05817` reached these fail-first assertions:

- CUE-636 offered playback of the latest delivery after the producer's revision was resolved, leaving the agent's revision without a task.
- CUE-642 repeated the original take after it was heard and kept comparing the two takes after both were heard.
- CUE-682 repeated 3,840 samples after the first half of the repaired passage was heard, where the remaining half had 1,920 samples. On the original-audio clock, `cue next` kept offering listening after the full passage was heard.
- CUE-683 offered no level-reduction script for either an overloaded scene or an overloaded program.
- CUE-684 offered general review for the voice while the agent's revision was open, with no script that reads the revision decision.

The existing CUE-497 overload measurement and CUE-636 priority and task-counting cases passed in the same run. Issue progression and ranking are handled in `packages/cue/internal/project/work_guidance.go`, and the unheard-range selection is handled in `packages/cue/internal/project/work_listening.go`.

Offline implementation verification passed with `fireweed verify --quick`. A separate check warmed the scene level cache, damaged a retained placement source, and confirmed that `cue check` still reported `STALE_AUDIO_SOURCE`.

## Provenance

- evals 2027-01-02T06:01:04.082727828Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1374 failing=10 passing=1364
- audit 2027-01-02T06:02:03.131219552Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T06:08:32.521852443Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1374 failing=0 passing=1374

## Audit

No findings; checked CUE-682, CUE-683, CUE-684, CUE-636, CUE-642
