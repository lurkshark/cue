---
fixes:
    - CUE-635
module: cue
phase: applied
run: 20270101T221729-925c2d6ebfc5415af3f3dad4
---

## Motivation

A writer can sketch a scene before casting it. When the project has no voices, the suggested first line looks up a voice that cannot exist. There is no value the writer can supply for `voice_id` that lets this script work.

## Interface

With a draft missing dialogue and an empty cast, have `cue next` lead to creating a voice before using it. The task may add the first line in the same preview. Supply all required inputs through `fill`. Continue to use existing voices when the project already has a cast.

## Added

## Modified

## Removed

## Decisions

When the cast is empty, preview the new voice and the draft's first spoken line together. Ask separately for the voice's delivery direction and the line's acting direction.

## Notes

Start with a story, all brief answers and `integrated-scene@2`. Add a scene with a title, the story and a beat. Leave `project.voices` empty. At `395386e`, the suggested script calls `project.voice(args["voice_id"])`. Running it with `iris`, `Morning`, `hello` and `pleased` for the listed fields returns `VOICE_NOT_FOUND`.

Exercise both project and scene guidance. Follow the printed commands, applying previews with a reason, until the scene has dialogue. Check that the next task advances and that an existing cast needs no duplicate voice.

The focused fail-first run of `env -u OPENROUTER_API_KEY -u FAL_KEY CGO_ENABLED=0 go test ./packages/cue/evals -run '^Test_CUE_635_' -count=1 -v` built successfully. `Test_CUE_635_NextCastsWhenADraftNeedsItsFirstLine` reached the supplied script at project and scene scope and returned `VOICE_NOT_FOUND` for `voice:iris` with an empty cast. Both existing-cast cases and the earlier CUE-635 eval passed. Both scopes reach `draftWorkStep` in `packages/cue/internal/project/work_guidance.go`.

The focused CUE-635 evals passed after implementation. At project and scene scope, applying the preview created the first voice and line together when the cast was empty, and reused the existing voice when one was present. In all four cases the next task advanced to recording guidance.

`fireweed verify --quick` passed with CGO disabled and provider keys unset. It reported case-count warnings for CUE-018, CUE-399, CUE-401, and CUE-449.

## Provenance

- evals 2027-01-01T22:21:46.864188623Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1141 failing=5 passing=1136
- audit 2027-01-01T22:22:17.382898908Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T22:27:31.115682651Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1141 failing=0 passing=1141

## Audit

No findings; checked CUE-635
