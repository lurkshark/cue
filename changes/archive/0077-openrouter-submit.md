---
audit_rounds: 1
module: cue
phase: applied
run: 20261223T064710-1cc889c1f12f5bbf716db720
---

## Motivation

A director needs actual OpenRouter recording through one controlled route for auditions, tests, scene and sound jobs.

## Interface

cue submit QUOTE --grant ID, cue jobs, cue show JOB. RunWith uses fake credentials and an intercepted HTTP transport, returning testdata/radio/relay.mp3.

Grant a quoted scene, withdraw a speaker’s permission, then submit the old quote. Assert zero new transport calls or holds, a recasting action and intact prior local recordings. Reattach the same bytes with fresh permission. The old grant must still fail.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### CUE-190
Before sending, Cue MUST revalidate quote, grant, attachment permission, policy, request fingerprint and available budget. Require OPENROUTER_API_KEY for new live work. On failure report the specific blocker with no POST or new hold. A provider-side cap is optional. A committed edit cannot trigger submission. Withdrawal invalidates affected outstanding quotes and grants even if identical bytes are later authorized again. Identify the affected voice and how to recast. Preserve unrelated permission and billing records.

### CUE-191
After durably reserving, Cue MUST send one POST to https://openrouter.ai/api/v1/audio/speech with Bearer authentication and only the exact compiled body. Use the same adapter for the built binary and RunWith. Demonstrate delivery only through an intercepted transport. Capture X-Generation-Id when supplied and explicitly record its absence otherwise. Retain provider, job, estimate and request identity. No credentials in output, history or receipts.

### CUE-192
Persist a verified, nonsilent MP3 and receipt before marking ready. Reopen as a playable take or casting/test result with provenance. Preserve prior selections and all component decisions. A new scene with no prior selection uses its matching take. Wrong content, invalid bytes, redirects and interrupted responses MUST NOT become ready or overwrite earlier files.

## Modified

## Removed

## Decisions

- An outstanding grant issued under delegated policy requires renewed producer authorization after the project switches to consultative policy.
- `cue jobs` and `cue show JOB` expose `status`, with `ready` for a verified delivery. Job detail retains `job`, `provider`, `request_digest`, and `estimate_micros`, and links the playable result in `take`. `generation_id` is a string when the response includes `X-Generation-Id` and JSON null when it omits the header.

- A submitted job starts as `reserved` and records `failed` when transport or delivery fails. Its hold stays pending until reconciliation, and the same quote or grant cannot create another attempt.

## Notes

- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(190|191|192)_' -count=1 -v` compiled and reached the public submit command for all three IDs. Valid submit invocations returned `USAGE` with zero transport calls. This leaves the preflight diagnostics, reserved POST, and playable result assertions red as expected.
- The fail-first evals use fixture MP3 bytes, fake credentials, intercepted traffic, and separate public CLI invocations for the pre-response ledger read and the post-response playback checks. The existing save and casting evals still cover foreign and missing grants when submit becomes available.
- Implementation can add submit dispatch and help in `packages/cue/internal/entry/run.go`, `spend.go`, and `help.go`. The writable project files `spend_grant.go`, `spend_budget.go`, `recording_quote_store.go`, and `generation_reference.go` cover preflight and reservation state. `wire_job.go` supplies the provider body, and `recording.go`, `recording_receipt.go`, and `audition_recording.go` supply the retained media and receipts. The public facade already injects credentials, clock, and transport. No stub is needed.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify openrouter-submit` passed the evals phase with 1,211 passing cases, 25 fail-first cases covering CUE-190 through CUE-192, and 7 skips. Fireweed reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117. The CGO-disabled root executable also built and returned offline `help jobs`.
- The CUE-191 audit follow-up builds the root executable with an eval transport added via a Go overlay. The binary and RunWith use the same POST and ready-job assertions. The targeted binary eval built successfully and reached `submit`, which returned `USAGE` with the dispatch still pending. An offline `prices openrouter` probe separately confirmed that the overlay captured the executable's HTTP request and supplied the local fixture.
- After the audit follow-up, `CGO_ENABLED=0 GOPROXY=off fireweed verify openrouter-submit` passed the evals phase with the same five B02 case-count warnings.
- Read the expected MP3 using its absolute path before creating the temporary project. The final assertion now compares playback to those original bytes across the working-directory change.

- The first executable run reached the intercepted transport and reopened the ready job before the relative fixture read failed. Repeated verification uses the corrected fixture, simulated credentials, and intercepted transport with no source overlay.

## Audit

No findings; checked CUE-190, CUE-191, CUE-192
## Provenance

- evals 2026-12-23T07:01:07.209156Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1243 failing=25 passing=1211
- audit 2026-12-23T07:02:10.407784Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- evals 2026-12-23T07:22:41.884901Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1244 failing=26 passing=1211
- audit 2026-12-23T07:23:17.175125Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T07:25:13.117009Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1246 failing=0 passing=1245

