---
module: cue
phase: applied
run: 20261223T095125-ddf83c62163478c3ae2d0f99
---

## Motivation

A director arriving without chat history needs one safe action and enough context to continue a real production.

## Interface

cue next, cue status, cue help next and cue context SCENE across stops. Exercise a partially cast project, interrupted recording, open choice, incomplete listen, final program and revised delivery.

Retire an unfinished scene and one with an unsettled charge. Resume without prompting for their recordings. Keep the outstanding bill visible and recover each scene’s prior work on restoration.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 1, 3, 7, 9, 12.

## Added

### CUE-207
When actions compete, Cue MUST preserve any playable delivery link and prioritize unresolved purchase exposure, pending editorial authority, applicable choice or verification, incomplete production work, then remaining approvals. Return actionable next_args, rationale, actor and a compact indication of the other open categories. Never conceal a current delivery behind a script approval.

### CUE-208
Expose the relevant scene, current media stage and time units, missing inputs, related decisions, cost exposure and targeted help topics. Replaying a suggested read-only action in a new process MUST target that same project revision or identify the conflict. Missing assets or obsolete previews MUST yield recovery actions without automatic purchase. Skip retired work and its reviews while surfacing any outstanding financial exposure. Preserve old deliveries and identify outdated membership.

## Modified

## Removed

## Decisions

- `next` returns `actor`, `reason`, and a compact `open_categories` array. Use `billing`, `editorial`, `choice`, `verification`, `production`, and `approvals` for outstanding categories. Choice and verification share a priority.
- `context SCENE` uses `missing_inputs` to identify the affected cue and required field. Its `review` entries carry the media stage, clock, and sample rate for frame coordinates. Raw recordings use `clock: "source"` and `source_sample_rate`. Related reviews use the existing `approvals` shape.
- Targeted help appears in `learn` as help topics or complete `cue help` commands. Project `status` and a scene's `context` use the existing `billing` shape when applicable. A retired scene's attempts remain visible in project billing.
- Read-only resume actions carry an absolute project directory and `--expect PROJECT REVISION`. A mismatch returns `STALE_RESUME_REVISION`. Delivery playback links use retained delivery references so earlier masters stay addressable across content revisions.

## Notes

- The public evals use fresh processes through `cue.RunWith`, with a separate project as the caller for replay. The MP3 is read before fixture setup changes directories. Each simulated purchase uses one intercepted POST with a fake credential. The evals use the ordinary `TMPDIR`.
- The focused CGO-disabled run reached the missing behavior for both IDs. CUE-207 reopened a playable 187,879-frame master with SHA-256 `2d51b2cbe1de4357b3fb967a7c2eadd5159d7d66415a445a43fdd7771157bfe7`, three saved alternatives, pending script approvals, a producer remedy choice, and a 15,000-micro hold. The hold settled to 431 micros, leaving 249,569 available. Playback kept taking priority over the bill, producer choice, comparison, and committed verification.
- CUE-208 replayed a review command after a content commit and received the newer revision without a conflict. Scene context omitted the casting blocker, raw review clock, related decisions, and billing. An expired comparison lacked fresh-preview guidance, and unavailable evidence still produced a playback action. The retired scene’s hold stayed visible, but routine listening displaced reconciliation. Project status still listed approvals for the retired chapter.
- The retirement journey reopened the original two-chapter master at 2,160,004 frames and SHA-256 `28acd77006f79cbd00d11424d2910b95720a4886bc9e2b07bf2e0264e7d7fe74`. The one-chapter revision retained 2,064,001 frames with SHA-256 `fa7137f2c5f694a9c3a4b33199d6f764c937703816d67afc7a7d8d137d41daf4`. The interrupted order held 49,520 micros throughout retirement and restoration, leaving 200,480 available. The first uncovered frame of the original chapter was 1,056,000 on its 48 kHz source clock.
- Implementation can extend `packages/cue/internal/entry/{run,issues,help}.go` and the existing resume, issue, and billing receipts for CUE-207. For CUE-208, `internal/entry/{run,review,issues,help}.go` and `internal/project/{setup,scene_context,scene_status,review,delivery_handoff}.go` are implementation-writable. The existing `RunWith` boundary supports these evals without a stub.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify operational-resume --json` passed the evals gate under the ordinary `TMPDIR`. The report recorded 1,340 passing cases and four expected failures, one for CUE-207 and three for CUE-208. The saved-copy spending and casting permission regressions passed. The only Fireweed diagnostics were existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The four assigned public evals passed in implementation with CGO disabled and the ordinary `TMPDIR`. CUE-207 reopened the 187,879-frame master with SHA-256 `2d51b2cbe1de4357b3fb967a7c2eadd5159d7d66415a445a43fdd7771157bfe7` across billing, producer choice, three saved alternatives, verification, and routine listening. The simulated 15,000-micro hold settled to 431 micros, leaving 249,569 available.
- CUE-208 reopened both the 2,160,004-frame master with SHA-256 `28acd77006f79cbd00d11424d2910b95720a4886bc9e2b07bf2e0264e7d7fe74` and the 2,064,001-frame revised master with SHA-256 `fa7137f2c5f694a9c3a4b33199d6f764c937703816d67afc7a7d8d137d41daf4`. The interrupted order kept its 49,520-micro hold and the 200,480-micro available balance through retirement, the revised delivery, and restoration. Replaying the review action from an unrelated caller opened a page covering frame 1,056,000 on the 48 kHz source clock before the commit and rejected the saved action after the content revision changed.
- The first full implementation check caught an earlier intake regression when the generated command changed an explicit absolute project path from its macOS alias to the physical path. Read-only resume actions now retain the caller's explicit absolute path and check the resolved project identity and revision. The focused rerun passed CUE-019, both saved-copy spending cases, and the hosted casting permission case along with the four assigned cases.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify operational-resume --json` passed the full implementation gate under the ordinary `TMPDIR` with 1,344 passing cases and zero failures. All four assigned cases passed. The only diagnostics were the five existing B02 case-count warnings.
## Audit

No findings; checked CUE-207, CUE-208
## Provenance

- evals 2026-12-23T10:05:53.428491Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1344 failing=4 passing=1340
- audit 2026-12-23T10:06:30.683584Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T10:20:29.47354Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1344 failing=0 passing=1344

