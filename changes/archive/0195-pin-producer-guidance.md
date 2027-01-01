---
fixes:
    - CUE-520
module: cue
phase: applied
run: 20270101T215207-9a02bf96608d8c1410860c9b
---

## Motivation

A producer listens to a voice and sends back an approval. If the director has changed the role in the meantime, following Cue's suggested command can record approval of a version the producer never reviewed. The same gap affects choices about a reported defect.

## Interface

Include `--revision REV` in every `attest decision` command suggested by `cue next` or an issue's remedy choices. Use the project revision presented for review. Preserve the target, verdict, project selection and reason placeholder. Keep the existing revision on commands to choose a saved change.

After a conflicting edit or decision, the suggested command must return `STALE_DECISION` and leave the decision history unchanged. An unrelated edit still allows the reviewed decision.

## Added

## Modified

## Removed

## Decisions

## Notes

Reproduced at `395386e` under the consultative policy. Add a voice named Bob without assigning it to a scene. Save `cue next voice:bob`, then apply `project.voice("bob").set_name("Changed role")`. Substitute a reason in the saved `next_args`. It records `approve` for the changed role. Passing the saved response's `revision` explicitly first rejects exactly this command.

For a recorded scene, file an issue and inspect both `cue next issue:signal` and `cue eval 'project.issue("signal")'`. The suggested producer commands for `edit`, `regenerate` and `accept` lack the revision. Exercise a changed issue and a still-current approval through the printed arguments. Include a delivery approval and a project selected by `--project`.

The CUE-520 evals ran against the current implementation with `CGO_ENABLED=0` and provider keys unset. The new voice and issue evals observed missing revisions, successful attestations after conflicting work, and added history entries. The delivery approval omitted its reviewed revision. The saved-change choice eval passed and confirmed it uses the saved preview's base revision after an unrelated commit.

`fireweed verify pin-producer-guidance` passed the evals phase and accepted the fail-first evidence.

The implementation can update approval and issue guidance in `packages/cue/internal/project/work_guidance.go` and `packages/cue/internal/project/script_issues.go`. The script result in `packages/cue/internal/scripthost/issues.go` and the status reader in `packages/cue/internal/project/work_status.go` also use issue guidance. These files are in implementation-writable locations.

Producer approval and remedy commands use the revision from the inspection that produced the guidance. Saved-change choices continue to use the preview's base revision.

`fireweed verify --quick` passed the implementation evals with `CGO_ENABLED=0` and provider keys unset. The evals confirmed that the printed commands reject conflicting work without adding history and allow the reviewed decision after unrelated edits.

## Provenance

- evals 2027-01-01T22:00:29.581310913Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1124 failing=6 passing=1118
- audit 2027-01-01T22:00:58.045460584Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T22:05:49.33834808Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1124 failing=0 passing=1124

## Audit

No findings; checked CUE-520
