---
module: cue
---

## Motivation

The chosen ferry timing measures correctly. A new director still needs to check the ring, joins and room by ear and leave an outcome separate from approval.

## Interface

Use cue.Run. Keep immutable application receipts. Use nonzero error.code on failures.

## Added

### new:verdict
review edit MUST include verify_args for `cue verify ID --revision REV --heard START END --result RESULT --note TEXT` with current ID, revision and returned range. Accept pass or fail. Return unchanged project and revision and check containing id, revision, sha256, start_frame, end_frame, result and text on the 48 kHz output. Nested next MUST report verification pass or fail, approval pending and point to show ID, whose checks preserve both outcomes in order.

### new:scope
verify MUST reject wrong active ID or revision as STALE_PROJECT, empty or out-of-bounds output range as INVALID_RANGE, blank note or unknown result as INVALID_VERIFICATION. Preserve next and checks on failure. A later brief change MUST return verification to pending while keeping historical checks. Verification MUST leave raw coverage unchanged. Help MUST distinguish listening before verification from approval.

## Modified

## Removed

## Decisions
