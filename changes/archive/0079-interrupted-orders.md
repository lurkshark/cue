---
module: cue
phase: applied
run: 20261223T074209-2553c28faefd8b43a12da1de
---

## Motivation

Losing a response or process after spending must not create a second order.

## Interface

cue recover JOB, cue jobs, cue next and cue submit. Exercise a stopped process and a lost response via public invocations.

Interrupt after durable receipt and audio storage but before marking ready. Exercise provider ID present, explicitly absent, removed and conflicting. Use an injected transport or a controlled subprocess to simulate interruption deterministically. Keep fault injection out of the production CLI. Assert exact transport counts, retained balance, playability and safe repeat recovery after reopening.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### CUE-195
On ambiguous timeout, transport error or invalid delivery, Cue MUST retain the attempt and hold as uncertain, expose recovery instructions and block duplicate submissions. Distinguish provider HTTP rejection evidence from connection failure. Do not assume a zero charge or retry an ambiguous POST.

### CUE-196
If local receipt and bytes are complete but ready status was interrupted, recover MUST validate the saved request, digest, decode and all recorded provider identifiers before atomically marking ready without a network call. Reject missing, partial or mismatched evidence and keep the hold. Repeating recovery is idempotent.

### CUE-197
When the response never supplied a generation ID, a complete verified local delivery tied to that attempt MUST recover as playable with billing unresolved. Keep the hold and block resubmission. Distinguish this from an ID removed from a receipt or conflicting with the attempt. Reject inconsistent records without changing the hold. Never invent an identifier.

## Modified

## Removed

## Decisions

- `cue jobs` exposes an ambiguous delivery as `status: "uncertain"`. Failed exchanges retain the submission diagnostic in `failure_code` and the observed response code in `http_status` when a response exists. When an interrupted order is the next recording task, `cue next` offers `recover JOB` in `next_args`.
- Successful `cue recover JOB` returns the retained job detail as `cue show JOB` does. An incomplete or inconsistent delivery returns `RECORDING_RECOVERY_REQUIRED` with the job reference as the subject and a corrective hint.
- An observed HTTP 4xx or 5xx records a failed exchange and leaves its hold pending. The recording handoff matches interrupted attempts by the current request fingerprint of the next missing job.

## Notes

- Added CUE-195–197 evals through `cue.RunWith`. The failure fixtures inject a timeout, a connection error, an interrupted response body, undecodable audio, and an HTTP rejection. They check the exact hold and exchange count while replaying both the original grant and an independently funded grant for the same fingerprint.
- A test-only SQLite trigger stops a submit subprocess immediately before its ready update. The fixture checks the bytes and receipt that survive the exit before changing individual records to exercise recovery failures. The fixture uses the existing `spend_submissions.status` update and `recording-<digest>.mp3` store. It reads and damages the staged `spend_delivery_receipts` row by `ref`, with `provider`, `generation_id`, `audio_sha256`, and `inputs` using the existing compiled receipt input shape. The successful cases check the retained take and receipt, playback, and repeat recovery in a fresh process. The negative cases isolate receipt, request, provider, digest, decoding, and generation ID checks.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(195|196|197)_' -count=1 -v` compiled and failed at runtime for all three IDs. CUE-195 returned `failed` for ambiguous outcomes, omitted retained HTTP evidence, and offered no recovery command. CUE-196 and CUE-197 reached the stop trigger after one intercepted POST and reopened with the original hold. The receipt and final audio were not durable at that point, and `recover` returned `USAGE` for both the present and absent ID cases. The corruption cases require intact staged evidence before introducing any fault.
- A public `probe` confirmed that the digest-mismatch fixture with an added ID3v1 tag is a different, decodable, nonsilent MP3. The earlier CUE-148, CUE-179, CUE-180, CUE-193, and CUE-194 evals passed with CGO disabled and the Go module proxy off.
- The implementation can extend `packages/cue/internal/project/openrouter_submission.go`, `spend_budget.go`, and `recording_receipt.go` for durable delivery evidence, ledger state, and local validation. `packages/cue/internal/entry/openrouter_submit.go`, `run.go`, and `help.go` are writable for the recovery action, diagnostics, and handoff. The retained facade already injects transports.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify interrupted-orders` passed the evals phase with 1,255 passing cases, one existing skip, and 21 expected fail-first results across CUE-195–197. Fireweed reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- The implementation durably saves the original MP3, the delivery receipt, and the attempt's observed generation ID before finalizing the take and ready status. The stopped-process fixture recovered the same playable take after reopening, including when the response omitted the ID. Missing or conflicting evidence left the hold intact, and recovery and both grant replays made zero further provider calls.
- The targeted offline Go run passed CUE-148, CUE-179–180, and CUE-190–197. `CGO_ENABLED=0 GOPROXY=off fireweed verify interrupted-orders` passed the implementation phase with 1,276 passing cases, including all 21 assigned cases, and one existing CUE-188 skip. The same five existing B02 case-count warnings remained.
## Audit

No findings; checked CUE-195, CUE-196, CUE-197
## Provenance

- evals 2026-12-23T07:56:22.782243Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1277 failing=21 passing=1255
- audit 2026-12-23T07:56:50.346311Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T08:07:36.251919Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1277 failing=0 passing=1276

