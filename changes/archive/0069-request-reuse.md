---
module: cue
phase: applied
run: 20261223T040929-6c7fc9793c1156f5fe3331ba
---

## Motivation

The producer needs to see why a take is current and why another needs recording.

## Interface

cue plan SCENE, cue check SCENE, cue import receipt FILE --take ID, project.impact(), cue status. Receipt includes canonical request, provider identity and audio digest.

Preview a change to the reading of a place name in a layered scene with four independent sound jobs. Check a single changed performance, four reusable jobs, affected approval tokens and no mutation. Compare the result after applying, then preview removal.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### CUE-171
Cue MUST match a compiled request and recording only after recomputing request and byte identities and checking decode. Report per-job matched, missing, stale and invalid distinctly. An external take without a receipt stays playable and unassessed for remote reuse. Reject mismatched receipts without binding them.

### CUE-172
Reverting a prompt MUST rediscover an intact matching earlier recording. Detect identical jobs across scenes without duplicate work. Changing a listening sample or local edit leaves request identities unchanged. Changing a permitted generation attachment MUST list only dependent speakers, scenes, recordings and downstream review impact. Withdrawing permission blocks fresh compilation for dependent roles. Preserve existing takes and historical receipts without treating them as current authorization.

### CUE-173
For compiled jobs, setting or removing a pronunciation MUST preview the exact changed and reusable requests by job and the associated approval and review impact. Unaffected sound jobs remain reusable. An unchanged spoken result preserves the request. Report conflicts between pronunciation and acting tags before applying.

## Modified

## Removed

## Decisions

- Receipt input uses `request` for one full job object from the compile export, `provider` for its provider route, and `audio_sha256` for the original recording bytes. A mismatch returns `INVALID_RECORDING_RECEIPT` with the take reference as subject, and take history exposes validated receipt summaries under `receipts` with `request_digest`, `provider`, and `audio_sha256`.
- For compiled jobs, plan and check expose `request_digest` and `request_status` with values `matched`, `missing`, `stale`, `invalid`, or `unassessed`. A matched row gives `request_take`, which can identify an earlier take or one from an identical job in another scene while `check` continues to report the local selection and its integrity in `take` and `status`.
- Impact recording rows expose `before_request_digest` and `after_request_digest` when the respective request compiles. Generation attachment and withdrawal results expose the usual `impact` object with the affected speaker references in `affected_voices`.

- An imported receipt must match the take's current compiled job at binding time. An identical import reuses the history entry and preserves the content revision.
- When several intact takes match, prefer the selected take and then the earliest validated matching receipt.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(171|172|173)_' -count=1 -v` built and produced fail-first evidence for all three IDs. CUE-171's plan and check lacked reuse states and receipt imports returned `USAGE`. CUE-172's generation attachment result lacked request and review impact, and the reversion and cross-scene tests stopped at the unavailable receipt import. CUE-173's set and removal previews lacked exact request digests for the performance and four sound jobs.
- The baseline passed the listening-sample and local-edit identity check, the unchanged spoken reading check, and the acting-tag conflict check. The pronunciation scenario also reached the committed change and confirmed the expected approval token changes and unchanged sound request digests. All fixtures use local WAVs, compile exports, and the injected offline transport.
- Implementation can extend `packages/cue/internal/entry/compile.go` and `run.go` for plan, check, and receipt routing, and `packages/cue/internal/project/compile_scene.go`, `recording.go`, and `recording_check.go` for matching and persistence. The existing `reference.go`, `generation_reference.go`, `impact.go`, and `glossary.go` paths are writable for attachment and pronunciation impact. The retained `api.go` boundary needs no stub or interface change.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify request-reuse` passed the evals phase with the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The corruption fixture swaps in a read-only replacement and restores the original after each case. This exercises the digest and decode checks under ordinary temporary-directory permissions.
- The original fixture reported a permission failure under default macOS temporary-directory permissions. Repeated verification after the fixture correction uses the normal temporary directory and unchanged media protections.

## Audit

No findings; checked CUE-171, CUE-172, CUE-173
## Provenance

- evals 2026-12-23T04:11:50.984789Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1111 failing=11 passing=1098
- audit 2026-12-23T04:12:12.740535Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T04:13:38.863949Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1113 failing=0 passing=1111

