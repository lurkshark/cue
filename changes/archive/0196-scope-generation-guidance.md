---
fixes:
    - CUE-638
    - CUE-640
module: cue
phase: applied
run: 20270101T220551-e9d6a5f7fd81f966697d5540
---

## Motivation

A producer reviewing permission for Iris can also authorize Bob's voice for generation by following `cue next voice:iris`. Only Iris appears in the displayed needs. Bob may belong to a different performer.

## Interface

Keep waiting changes discoverable through each voice whose permission they require, even before that voice has a scene. Show the same relevant needs in scoped `project.status` and `cue next`.

When an apply command would require permission outside the displayed scope, direct the caller to review the whole change with `cue next CHANGE`. Never include an undisclosed voice in the suggested permissions. Keep one atomic apply with all required permissions available after reviewing the full change.

## Added

## Modified

## Removed

## Decisions

## Notes

Reproduced at `395386e` with Iris speaking in scene 01 and Bob unused. In one run set a different two-second WAV as the reference for each voice. Leave the change pending.

- `cue next voice:iris` lists only `voice:iris` in `needs`, while `next_args` includes both `--permit-generation bob` and `--permit-generation iris`. Filling in just the reason and executing it sets both references.
- `cue next scene:01` suggests both permissions with neither in the editorial row. `cue next voice:bob` omits the waiting change entirely.
- `cue next CHANGE` lists both voices. Supplying only Iris to `cue apply` correctly fails with `GENERATION_PERMISSION_REQUIRED` for Bob.

Follow the scoped guidance in a fresh process and verify that neither reference is permitted before the whole change is reviewed. Also cover a change requiring permission only for the scoped voice.

Fail-first at `ce2a30a` with `CGO_ENABLED=0` and provider keys unset:

- `Test_CUE_638_ScopedGenerationGuidanceOpensWholeChangeBeforeApplying` failed for all three scopes. Following the attached voice and scene guidance in fresh processes applied both references. The unused voice offered an intake step instead of review.
- `Test_CUE_640_StatusAndNextShareScopedGenerationNeeds` failed because both views omitted the waiting change for the unused voice.
- `Test_CUE_638_SingleVoiceGenerationGuidanceCanApplyInScope` passed.

The implementation can update waiting-change selection and displayed needs in `packages/cue/internal/project/work_status.go` and choose the corresponding next action in `packages/cue/internal/project/work_guidance.go`.

The focused CUE-638 and CUE-640 evals passed with `CGO_ENABLED=0` and provider keys unset. An offline CLI check with a 4,000-character voice ID confirmed that an oversized apply suggestion leads to a read-only status query. Running that query in a fresh process recovered the permission need while the reference was still unset. A subsequent apply set the reference at the revision on its receipt.

`fireweed verify --quick` passed.

## Provenance

- evals 2027-01-01T22:10:46.41956484Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1134 failing=6 passing=1128
- audit 2027-01-01T22:11:16.543829452Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T22:17:27.01982671Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1134 failing=0 passing=1134

## Audit

No findings; checked CUE-638, CUE-640
