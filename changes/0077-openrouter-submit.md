---
module: cue
---

## Motivation

A director needs actual OpenRouter recording through one controlled route for auditions, tests, scene and sound jobs.

## Interface

cue submit QUOTE --grant ID, cue jobs, cue show JOB. RunWith uses fake credentials and an intercepted HTTP transport, returning testdata/radio/relay.mp3.

Grant a quoted scene, withdraw a speaker’s permission, then submit the old quote. Assert zero new transport calls or holds, a recasting action and intact prior local recordings. Reattach the same bytes with fresh permission. The old grant must still fail.

Use the retained cue.Run or cue.RunWith boundary. See cue-design.md §§ 5, 10.

## Added

### new:openrouter-submit-preflight
Before sending, Cue MUST revalidate quote, grant, attachment permission, policy, request fingerprint and available budget. Require OPENROUTER_API_KEY for new live work. On failure report the specific blocker with no POST or new hold. A provider-side cap is optional. A committed edit cannot trigger submission. Withdrawal invalidates affected outstanding quotes and grants even if identical bytes are later authorized again. Identify the affected voice and how to recast. Preserve unrelated permission and billing records.

### new:openrouter-submit-send
After durably reserving, Cue MUST send one POST to https://openrouter.ai/api/v1/audio/speech with Bearer authentication and only the exact compiled body. Use the same adapter for the built binary and RunWith. Demonstrate delivery only through an intercepted transport. Capture X-Generation-Id when supplied and explicitly record its absence otherwise. Retain provider, job, estimate and request identity. No credentials in output, history or receipts.

### new:openrouter-submit-receipt
Persist a verified, nonsilent MP3 and receipt before marking ready. Reopen as a playable take or casting/test result with provenance. Preserve prior selections and all component decisions. A new scene with no prior selection uses its matching take. Wrong content, invalid bytes, redirects and interrupted responses MUST NOT become ready or overwrite earlier files.

## Modified

## Removed

## Decisions
