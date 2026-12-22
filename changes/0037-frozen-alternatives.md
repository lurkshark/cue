---
module: cue
---

## Motivation

Three pauses need independent auditions and a later decision without re-executing the recipe.

## Interface

scene.candidate(label=...,edit=...,issue=...), candidate.listen(start,end), candidate.propose(), cue run --propose, cue proposals, cue show ID and cue listen ID.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 4, 6, 8, 11.

## Added

### new:frozen-alternatives-freeze
Capture the current staged inputs plus supplied edit without installing it. Each alternative MUST retain its own immutable operations, label, base, dependencies, renderer settings, impact and exact labeled stereo windows even if variables are later mutated. A separately labeled listen cannot substitute for its evidence.

### new:frozen-alternatives-save
Only explicit --propose MUST durably save the nominated set atomically with IDs and expiry. Leave content unchanged. Preview nominations produce no actionable IDs. Reject empty sets, mixed modes, nomination during direct apply, missing evidence and any late failure without partial proposals. Require the same repair authorization for each nominated alternative as for direct application. Bind each affected decision and evidence window to that option.

### new:frozen-alternatives-replay
List and show MUST recover the whole comparison, source clocks, policy requirements and preview identity in a fresh process. listen MUST reproduce the stored preview with ordered stereo parts and no rerun. Preserve siblings for comparison and report stale or expired applicability separately.

## Modified

## Removed

## Decisions
