---
module: cue
phase: applied
run: 20261222T043639-e2f71b352b4559a880b71727
---

## Motivation

The chosen ferry timing measures correctly. A new director still needs to check the ring, joins and room by ear and leave an outcome separate from approval.

## Interface

Use cue.Run. Keep immutable application receipts. Use nonzero error.code on failures.

## Added

### CUE-048
review edit MUST include verify_args for `cue verify ID --revision REV --heard START END --result RESULT --note TEXT` with current ID, revision and returned range. Accept pass or fail. Return unchanged project and revision and check containing id, revision, sha256, start_frame, end_frame, result and text on the 48 kHz output. Nested next MUST report verification pass or fail, approval pending and point to show ID, whose checks preserve both outcomes in order.

### CUE-049
verify MUST reject wrong active ID or revision as STALE_PROJECT, empty or out-of-bounds output range as INVALID_RANGE, blank note or unknown result as INVALID_VERIFICATION. Preserve next and checks on failure. A later brief change MUST return verification to pending while keeping historical checks. Verification MUST leave raw coverage unchanged. Help MUST distinguish listening before verification from approval.

## Modified

## Removed

## Decisions
## Audit

No findings; checked CUE-048, CUE-049
## Provenance

- evals 2026-12-22T04:37:09.713704Z agent=manual fireweed=0.3.1 playbook=5e05bacdae954379b468564c11429c5532016e26a7afbcd418f9bdb9441e151c tests=49 failing=2 passing=47
- audit 2026-12-22T04:37:33.441856Z agent=manual fireweed=0.3.1 playbook=af82dfbbb21a41a13c693f48de95ff7540e3b1a20f18c8f6a1a65e0106b7dc96 tests=0 failing=0 passing=0
- impl 2026-12-22T04:38:09.240706Z agent=manual fireweed=0.3.1 playbook=5f856d6bcab308b9ff1a8a7c03b9d2547744112aba81dd30dea8f61ec8062b03 tests=49 failing=0 passing=49

