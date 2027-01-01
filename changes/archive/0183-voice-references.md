---
module: cue
phase: applied
run: 20270101T084553-be5d32327a9c0fd0e27dc414
---

## Motivation

A generation reference is a recording of someone's voice that leaves the machine. Using it needs permission that a script can't give itself.

## Interface

- `voice.add_sample(audio, label=)`, `voice.samples`.
- `voice.set_reference(audio_or_take)` for generation, `voice.clear_reference(reason)`, `voice.generation_ref`.
- `cue apply CHANGE --permit-generation VOICE --reason TEXT`, once for each voice.

## Added

### CUE-567
A voice MUST accept any number of listening samples in order. They never enter a request and never change one.

### CUE-568
A change that sets a generation reference MUST list the voice in `needs`. Applying it without `--permit-generation` for that voice fails with `GENERATION_PERMISSION_REQUIRED`. The permission covers exactly that recording and is kept with the reason.

### CUE-569
Clearing a reference MUST withdraw the permission at once and keep the recording for listening. Setting the same recording again needs a new permission. An earlier change can't bring an old permission back.

### CUE-570
A generation reference MUST be 2 to 30 seconds of sound that isn't silent, taken whole from its source, which can be an MP3. Shorter audio is never repeated to fill it. The original file and its digest are kept, and a source that has changed fails.

### CUE-571
`review.voice` MUST put the voice's listening samples first and then its selected performances, in scene order. Comparing never gives permission to send a sample to a provider.

### CUE-572
`voice.generation_ref.digest` MUST be the digest of the audio as it is sent to a provider. The original file is kept with its own digest.

## Modified

## Removed

## Decisions

- Permission to send a voice clip to a provider can be withdrawn. History keeps the withdrawal and its reason, and using the clip again needs new permission.

- A request that uses a voice clip needs current permission for it and an intact, nonsilent file that matches its recorded digest.

- Using a voice clip for generation needs explicit permission for that voice and that exact take. A listening-only clip needs no permission.

- A withdrawal adds the original to listening samples if that recording is not already there. Repeated explicit sample entries keep their separate labels and positions.
- The consultative policy still governs edits to recorded scenes' voices. A withdrawal can take effect without a producer's editorial choice.

## Notes

- With `CGO_ENABLED=0` and the provider keys unset, `go test ./packages/cue/evals -run '^Test_CUE_(444|478|512|519|567|568|569|570|571|572)_' -count=1 -v` reproduced fail-first for every new ID. The baseline lacks the voice sample and generation-reference script operations. The existing MP3 import, passage review, approval input, and scene staleness cases passed.
- The existing `Test_CUE_512_VoiceSampleAndPermissionAreApprovalInputs` is guarded by help for `voice.add_sample`. Implementing this change activates the case and its voice, take, and scene approval assertions.
- `Test_CUE_567_ListeningSamplesDoNotChangeCompiledRequests` waits for `production.compile` in plan-recordings. `Test_CUE_572_SubmitSendsOnlyThePermittedPreparedAudio` waits for `submit` in submit-orders and inspects the WAV attachment with an injected OpenRouter transport. Both cases skipped at baseline. The active cases compare the retained original and exact prepared WAV digests and exercise permission and withdrawal without these commands.
- An offline fixture check confirmed that scene 07 precedes scene 03 in voice review and that marking an unselected take leaves the selected excerpts in that order. The synthetic MP3 decodes to 146,304 frames. The stereo WAV written by the public mix API exactly matched Cue's offline stereo playback bytes.
- Implementation can add script operations in `packages/cue/internal/scripthost/intake.go`, extend review in `packages/cue/internal/scripthost/passages.go`, and use `packages/cue/internal/command/script.go` with the saved-change, voice-sample, and generation-reference files under `packages/cue/internal/project`. These locations are implementation-writable and the existing baseline provides fail-first evidence.
- With `CGO_ENABLED=0` and provider keys unset, the expanded saved-change, help, audio import, listening comparison, editorial policy and voice-reference evals passed. The two evals that require `production.compile` and `submit` retained their future-change skips.
- The targeted evals `go test ./packages/cue/evals -run '^Test_CUE_(451|453|512|567|568|569|570|571|572)_' -count=1 -v` passed with the same two skips. An isolated CLI check confirmed that a separate reference preview made before a withdrawal fails with `STALE_CHANGE` naming `voice:keeper`, even with a new apply flag. Both applying and withdrawing the permitted MP3 reported zero decoded frames and zero validation passes.
## Provenance

- evals 2027-01-01T08:54:58.194630402Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=823 failing=10 passing=807
- audit 2027-01-01T08:55:26.473787186Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T09:06:26.615779925Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=823 failing=0 passing=818

## Audit

No findings; checked CUE-567, CUE-568, CUE-569, CUE-570, CUE-571, CUE-572
