---
audit_rounds: 1
bases:
    CUE-518: cb3dc882
module: cue
phase: applied
run: 20270102T023434-dd47aa565d880a2fe71a0dff
---

## Motivation

A producer listens to a script and asks for a revision. Under the default policy the agent can approve that same script a moment later without changing anything, and the producer's request disappears from the list of open work.

## Interface

After a producer's `revise`, `project.decide` refuses the agent's approval of that target with `APPROVAL_BLOCKED` while the target is still the version the producer saw. The error names the decision. Once the target has changed, the agent can approve the new version. The producer can approve at any time, with or without a change. A note is always possible.

## Added

## Modified

### CUE-518
Under the delegated and autonomous policies, approvals by the agent MUST count for voices, scripts, takes and scenes, except for the version on which the producer last asked to `revise`. Approving that version fails with `APPROVAL_BLOCKED`. Under the consultative policy only the producer's count, and the agent can record just `note` and `revise`. A decision about a delivery is always the producer's.

## Removed

## Decisions

- @spec(CUE-518) A producer's request to revise outranks the agent's own judgment under every policy. Going back to the version the producer saw brings the request back.
- A producer approval resolves the request for the version it covers. A newer producer revision request replaces the earlier request for that target.

## Notes

The producer decided this after the review of `395386e`, where `project.decide("script:01", "approve", ...)` applies immediately after the producer's `revise` and counts.

Cover a voice, a script, a take and a scene, under the delegated and the autonomous policy. Change the target and approve it, change it back and try again, and repeat the check in `cue apply` when the request arrives after the run (CUE-517). A `revise` on a scene's script also keeps the scene from being approved, because the scene waits for its script. The agent's own `revise` doesn't block its later approval.

The offline eval `Test_CUE_518_ProducerRevisionBlocksAgentApprovalOfTheSameVersion` failed on the baseline for all four targets under both policies. The previews accepted an approval of the version under revision, including after a reversible glossary change restored the previous script, take and scene versions. The voice fixture changes the voice card, which creates a new version. The saved approvals returned `STALE_CHANGE` when the producer's request arrived after the preview. `Test_CUE_518_ProducerScriptRevisionBlocksApprovalOfItsScene` passed on the baseline under both policies.

The audit correction covers two distinct versions of each reversible target (script, take and scene) under both policies. After the producer requests a revision of the newer version, the agent can approve the restored earlier version. Returning to the newer version still requires `APPROVAL_BLOCKED`. The focused offline baseline run reached both versions in all six cases. Approval of the earlier version applied successfully, and the baseline incorrectly accepted approval previews of the newer version before and after that apply.

`packages/cue/internal/project/decision_run.go` handles agent approvals at preview and apply. `packages/cue/internal/project/review_ledger.go` resolves the current decision and open revision requests. Both files are implementation-writable.

The focused offline CUE-515, CUE-517 and CUE-518 evals passed with the implementation. CUE-517 continues to reject saved approvals with `STALE_CHANGE` when the producer's request arrives after preview.

`fireweed verify --quick` passed with CGO disabled and provider keys unset. Fireweed reported advisory eval case-count warnings.

## Provenance

- evals 2027-01-02T02:41:03.662179912Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1286 failing=11 passing=1275
- audit 2027-01-02T02:42:05.100672105Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- evals 2027-01-02T02:45:53.274118816Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=1286 failing=11 passing=1275
- audit 2027-01-02T02:46:37.694017288Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T02:54:09.304759392Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1286 failing=0 passing=1286

## Audit

No findings; checked CUE-518
