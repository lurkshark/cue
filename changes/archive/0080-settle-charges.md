---
module: cue
phase: applied
run: 20261223T080737-497f8ccdf22945a4b5699cf8
---

## Motivation

The Double Shadow exceeded a local hold on one job. The operator needs the actual cost even above a reservation.

## Interface

cue sync-cost JOB, cue charge JOB MICROS --reason TEXT, cue budget, cue jobs.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### CUE-198
Cue MUST use an authenticated GET to https://openrouter.ai/api/v1/generation?id=REMOTE_ID. Verify data.id, accept nonnegative decimal data.total_cost and round upward to whole micros without float drift. Mismatched IDs, malformed costs and absent data retain holds. Settled jobs skip lookup.

### CUE-199
An explicitly verified manual charge MUST settle a missing ID, fal job or uncertain attempt once, including a confirmed zero. Reject conflicting settlement, missing reason and invalid amount. Replace the hold with the actual charge and show excess per job and in aggregate without double counting. Preserve uncertainty about delivery separately. A recovered delivery without a provider ID MUST skip remote lookup and offer manual settlement while remaining playable. Until settlement retain its full hold.

## Modified

## Removed

## Decisions

- A settled `jobs` row exposes integer `charge_micros` and `overrun_micros`, including explicit zeroes. An unsettled row has no confirmed charge.
- Repeating a manual charge with the same verified amount and reason succeeds without a second ledger entry. A settled `sync-cost` succeeds without credentials, and `sync-cost` for a recovered job with no generation ID offers `cue charge` with that job's reference.
- OpenRouter billing accepts a JSON number or a string using JSON number syntax, including decimal exponent notation. Both the charge and the confirmed project total must fit in signed 64-bit micros.
- An OpenRouter job with a retained generation ID uses `sync-cost` for initial settlement. An uncertain attempt also accepts a verified manual charge.

## Notes

- The new evals exercise `cue.RunWith` with retained synthetic MP3 bytes, simulated credentials and injected transports. They check the exact billing GET, numeric precision on both sides of a whole-micro boundary, invalid response preservation, settlement above and below a hold, confirmed zero, conflict and validation failures, and repeat settlement without another request or ledger entry.
- Recovery coverage reuses the stopped-submission fixture to check playback and the full hold before settling a recovered delivery without an ID. The fal eval creates its quote and grant through Cue, then seeds one retained reservation through the existing SQLite tables because fal submission is assigned to a later change. All settlement assertions use the public commands.
- `CGO_ENABLED=0 GOPROXY=off go test ./packages/cue/evals -run '^Test_CUE_(198|199)_' -count=1 -v` compiled and reached genuine fail-first assertions for both IDs. CUE-198 reopened ready jobs with intact holds, then `sync-cost` returned `USAGE` and made no billing GET. CUE-199 reached `charge` for the missing-ID delivery, recovered delivery, and fal reservation, and each returned `USAGE`. The recovered job played before settlement.
- Settlement can use the implementation-writable command dispatch and help in `packages/cue/internal/entry/run.go` and `help.go`, with billing handlers beside `spend.go` and `openrouter_submit.go`. The ledger and job summaries can extend `packages/cue/internal/project/spend_budget.go`. The retained facade already injects the clock, environment and transport, so no stub is needed.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify settle-charges --json` exited zero for the evals phase with 18 expected fail-first cases across CUE-198 and CUE-199. Fireweed reported the existing B02 case-count warnings for CUE-005, CUE-013, CUE-018, CUE-060, and CUE-117.
- Enabling `charge` activated the earlier CUE-188 zero-limit eval. The ledger agreed across reopen paths, but the follow-up arguments differed between explicit and discovered project roots. `jobs` now scopes those arguments to the resolved root, and the focused help, save, casting, budget, submission, recovery, and settlement evals passed.
- `CGO_ENABLED=0 GOPROXY=off fireweed verify settle-charges --json` exited zero for implementation. The full module suite passed, including all 15 cases for CUE-198 and all 3 for CUE-199. The existing B02 case-count warnings were the only diagnostics. Provider verification used injected transports, simulated credentials, and local synthetic media.

## Audit

No findings; checked CUE-198, CUE-199
## Provenance

- evals 2026-12-23T08:18:53.791982Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1295 failing=18 passing=1276
- audit 2026-12-23T08:19:28.065438Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T08:29:12.214178Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1295 failing=0 passing=1295

