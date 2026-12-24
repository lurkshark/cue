---
module: cue
phase: applied
run: 20261223T105520-d9287df6eb878b9c1415cfaf
---

## Motivation

A producer needs independent evidence that the whole production still plays and that its bills, decisions and revisions are accounted for.

## Interface

cue check program --audit [--cold]. Exercise a two-scene imported drama and a simulated paid production through the retained entry point. Keep both complete journeys in the permanent evals, including fresh invocations at each handoff.

1. Start from testdata/radio/source.txt. Set up Point Orra, author two scenes, import the descending signal and locate both tones. Log the defect and the delegated choice. Compare three distinct repairs. Save the alternatives, then switch from delegated to consultative before apply. Confirm rejection leaves the original intact. Record a simulated producer choice under the new policy, refresh the alternatives, then apply the chosen one in a later invocation. Never infer approval from the choice. Verify the rising order from output samples and check audition equality, evidence, preservation of the original and unchanged spending. Reuse the signal with different room treatments, assemble, publish, reopen and reproduce the cold master from committed state.
2. Use a recording transport to cast a voice, attach the permitted sample, compile directed speech with a pronunciation override, estimate, grant, submit, reuse, reconcile and deliver. Include a layered OpenRouter sound order with a complete response but no generation ID. Interrupt after local persistence. Recover it across processes, verify playback with the full hold outstanding and no second POST, then settle once from simulated billing evidence. Check exact request counts, balances and handoff guidance. Change only the sound direction and verify selective invalidation. No real credentials, billing or network.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 1, 3, 7, 9, 12.

## Added

### CUE-211
Produce a compact verification report of chapter and master hashes, exact frames, selected take provenance, reused requests, unresolved issues, heard versus uncovered intervals, approval scope, holds and confirmed charges. A cold check MUST independently reproduce the selected output without modifying content, spending, decisions or selected versions. Report the policy and decision used for each repair and distinguish recovered audio with missing billing identity from settled work.

### CUE-212
A missing chapter, altered source, obsolete selection, stale approval and outstanding hold MUST be distinguishable with affected targets and recovery actions. A technically intact but artistically unapproved or incompletely reviewed delivery MUST remain identifiable as such. Do not equate an intact file with a human verdict.

## Modified

## Removed

## Decisions

- Audit the saved delivery selected by the handoff. Return its verification in `master`, with `status: verified` for intact bytes, and ordered `chapters` with manifest bounds, hashes, `artifact_digest` and `selected_takes` in job order using the recording and request-match fields from take inspection and scene checks.
- Only `--cold` adds `cold` with the recomputed digest, frames and chapters using the saved mastering settings and current committed inputs. Report `reproduced` for an exact match even if a saved output is missing, and expose the actual new digest and frames if the selection has changed.
- Use `review` with half-open `heard` and `uncovered` frame intervals, `approvals` with the attributed decision when present, `open_issues` for unresolved evidence and `repairs` with the applicable resolution, prior choices and verification. Pending approval and partial review are independent of technical findings.
- Report `billing.budget` and `billing.jobs` using the ledger fields, adding `billing_state` to distinguish `missing_generation_id` from `settled`. Each finding in `findings` identifies its target and recovery hint, using `MISSING_CHAPTER` for the chapter artifact, `ALTERED_SOURCE` for the take, `OBSOLETE_SELECTION` for the scene, `STALE_APPROVAL` for the decision target and `OUTSTANDING_HOLD` for the job.

- Inspect the latest saved render, including an unpublished master or a missing output. Report technical failures with a nonzero exit and retain the full report. Stale approvals and billing holds supply separate recovery actions without making intact audio fail verification.
- Keep the take references used to render each chapter in the receipt. Show them in `rendered_takes` alongside the current selections so a changed recording can be traced.

## Notes

- Both public journeys and the independent damage and stale-selection cases reach the new command. The existing implementation rejects ordinary and cold audit arguments with USAGE for CUE-211 and CUE-212.
- The imported journey measures 440 Hz followed by 880 Hz and reuses both notes across two rooms. The paid fixture counts three simulated submissions and two billing lookups, including a subprocess interruption with a retained response and no generation ID.
- Implementation can extend packages/cue/internal/entry/run.go, program.go and help.go and add packages/cue/internal/project/delivery_audit.go. The retained interface already accepts the command arguments.
- The imported master has 294,001 frames at 48 kHz with 6,000 frames between chapters. Its SHA-256 is `2b90c2dfea050cb2fbea4933a73ac26eacbe902c996f492a83e6beebf1aa1cc5`. The simulated layered master has 167,040 frames and SHA-256 `287045f4296ed6d9cd43a62745415a949d46b3489676a25be5d3a5ae779627a2`. The sound job held 3,000 micros alongside 1,555 confirmed. A single settlement took the total to 3,528 confirmed with zero held.
- The focused CUE-211 and CUE-212 evals passed, including read-only tree comparisons, reproduction after saved outputs were removed and a digest comparison against a fresh render after changing the selected take. Cold reproduction uses a temporary PCM spool, bypasses the program caches and recompiles committed layers from their draft and recordings.

## Audit

No findings; checked CUE-211, CUE-212
## Provenance

- evals 2026-12-23T15:39:31.155283Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=1381 failing=12 passing=1369
- audit 2026-12-23T15:40:08.714462Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-23T15:46:36.427483Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=1381 failing=0 passing=1381

