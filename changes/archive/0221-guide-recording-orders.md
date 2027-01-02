---
fixes:
    - CUE-635
module: cue
phase: applied
run: 20270102T051016-e7d0f7ef3224a620aac12a66
---

## Motivation

The design lets an agent take a story to a finished drama by following `cue next`. With a generating strategy the path ends at the first recording. Cue asks for a WAV file that nobody has, even when the producer has already granted the order that would make it.

## Interface

For a missing recording, `cue next` first looks at what already exists. It continues an order that still matches, and then considers a new one.

| Situation | Next task |
| --- | --- |
| A granted order has unsent parts for this scene | `cue submit ORDER` |
| A prepared order waits for a grant | `cue grant` for the producer, with the order's suggested reserve |
| The reserve is more than is available | `cue budget` for the producer, with the amount that is missing |
| The plan can order the job | A script with `production.order` for the scene's missing jobs |
| The job is blocked, for instance by a missing provider voice | The task that removes the reason |
| The strategy can't generate the job | `scene.add_take`, as now |

Each answer that leads to a purchase says that a file can be added with `scene.add_take` instead, and it states the estimate. A job without a price asks the producer for `--unpriced`. Pending and uncertain parts keep their place at the top of the list.

## Added

### CUE-680
For a missing recording that the strategy can generate, `cue next` MUST lead to an order, then to the producer's grant, then to `cue submit`. It gives one step at a time, with the order, the estimate and the reserve. An order that still matches is continued, and never prepared twice.

### CUE-681
A step that sets the budget or grants an order MUST name the producer as the one who decides. Reading `cue next` never prepares, grants or sends anything.

## Modified

## Removed

## Decisions

- @spec(CUE-680) One suggested order covers the missing jobs of one scene, so that the first purchase stays small enough to listen to before the next.

## Notes

`recordingWorkStep` in `packages/cue/internal/project/work_guidance.go` returns `importWorkTake` for every missing recording once the voices are cast. It never reads the plan or the orders. CUE-635 already asks for a task to "order or add a recording".

Follow the printed commands with the offline provider fixture, from a cast scene to a stored recording, in a new process for each step. Cover a zero budget, a scene with two missing sounds, an expired grant, an order that no longer matches after an edit, a job without a price, and a scene whose strategy can't generate music. Use no real key and no network.

The change `use-matching-takes` offers a matching recording from another scene before anything else. Keep that first.

- The focused CGO-disabled eval run without provider keys reproduced the missing guidance for CUE-635, CUE-680, and CUE-681. After casting or when a job or order was ready, `next` still requested a file. The earlier ordering and recovery evals and the new pending, uncertain, matching-take, and music-import cases passed on this baseline.
- The implementation can add decision logic in `packages/cue/internal/project/work_guidance.go` and use the existing planning and order storage functions in `packages/cue/internal/project`.
- The recording guidance uses the current plan and frozen order parts to continue a matching local order. A missing generation reference still allows a local take to be added and the guidance names the reference and permission needed to generate the performance.
## Provenance

- evals 2027-01-02T05:18:14.129634933Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1364 failing=7 passing=1357
- audit 2027-01-02T05:19:31.267695054Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T05:27:54.568941039Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1364 failing=0 passing=1364

## Audit

No findings; checked CUE-680, CUE-681, CUE-635
