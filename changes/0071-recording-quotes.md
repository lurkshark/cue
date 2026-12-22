---
module: cue
---

## Motivation

Once references exist the agent must separate fresh work, reused takes and optional tests.

## Interface

cue estimate SCENE, cue show QUOTE, production.quote(request). Host-issued clock through RunWith.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 9–11.

## Added

### new:recording-quotes-quote
Cue MUST return per-job model, provider, duration or bytes, references, fingerprint, estimate, proposed reserve and action. Freeze a retrievable expiring quote for eligible committed requests. Group exact duplicates and exclude reuse, duplicates and unresolved jobs from new spend. Distinguish zero cost, unknown cost and blocked work.

### new:recording-quotes-stale
Recheck current committed request and attachment inputs on quote inspection. A stale, expired or preview-only quote MUST explain how to refresh and cannot be submitted. A staged hosted quote MUST reveal impact without making a purchase or granting authority.

## Modified

## Removed

## Decisions
