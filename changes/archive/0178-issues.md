---
module: cue
phase: applied
run: 20270101T051954-d53c04e70679384a571a460d
---

## Motivation

A defect moves from a report with evidence, through a choice of remedy, to a check of the result. #60 and #75 found the same path harder than it should be, because each step was a separate command with its own version to copy.

## Interface

- `scene.add_issue(id=, audio=, start_ms=, end_ms=, expected=, observed=, remedies=, recommend=, significant=)`. `remedies` is a list of names or a dictionary from names to reasons. Without it, an issue offers `edit`, `regenerate` and `accept`.
- `issue.choose(remedy, reason=)`. The producer's choice is `cue attest decision issue:ID REMEDY --reason TEXT`.
- `scene.candidate(label, edit=, issue=)`, `scene.set_edit(audio, issue=)` and `issue=` on every method that changes sound.
- `issue.verify("pass"|"fail", start_ms=, end_ms=, evidence=)`, `issue.audio`, `project.issues`, `project.issue(id)`.

## Added

### CUE-521
An issue MUST keep the exact audio and range it was heard in, with what was expected and what was observed. That audio stays playable. A blank field, a range outside the audio, or an unknown remedy fails.

### CUE-522
An open issue MUST show its remedies with the recommendation, who may choose, and the script that records the choice. Reporting or replaying an issue never chooses a remedy.

### CUE-523
Under the delegated policy the agent MUST be able to choose a reversible local edit. A remedy marked as significant or as extra spending needs the producer. The consultative policy leaves every choice to the producer. The autonomous policy leaves none, apart from spending.

### CUE-524
A choice MUST name one offered remedy and a reason, and hold for the issue as it is now. New evidence or a new policy asks for a new choice. Choosing `regenerate` orders nothing.

### CUE-525
`issue.verify` MUST be about the committed result, with `start_ms` and `end_ms` on the clock of `scene.mix.render()`, over a range that contains the changed passage. For `accept` it is the audio and clock of the issue. Audio from a change that hasn't been applied, or from something else, fails. The issue gives the range to check on that clock.

### CUE-526
A pass MUST close the issue, and a fail opens the choice again. Both keep their evidence. A new issue can replace a closed one with `supersedes=`. Neither one approves anything.

### CUE-527
A change that alters audio under an open issue MUST name the issue and follow its chosen remedy, or it fails and lists the issues it touches. This covers every way of changing the sound, including moving it. `cue apply` MUST check this again, so an issue filed or reopened after the run also blocks the change. Changes elsewhere in the scene need nothing.

### CUE-528
A producer's choice on an issue MUST also cover the edit that carries it out, or for `regenerate`, selecting the new take and going back to the old one. Anything else that the change edits needs its own choice.

### CUE-529
When audio under a closed issue changes, the issue MUST ask for a new check of the affected range. A change that leaves that audio as it was doesn't reopen it.

### CUE-530
`regenerate` MUST count as extra spending. `edit` and `accept` are local, unless the issue lists them in `significant`. A remedy has to be applied before the change that carries it out, so a change that does both fails and says to apply the choice first.

### CUE-531
`candidate.listen(start_ms, end_ms)` MUST play that range of the candidate's own mix, also after later edits in the script. The audio ID is in `previews` of that change, and the same frames of the applied scene are identical.

## Modified

## Removed

## Decisions

- An issue can cite any retained recording of its scene, even when another take is selected.

- The remedies for an issue are edit, regenerate and accept. Compare them on quality, continuity, performance risk and cost.

- Filing an identical issue again returns the saved issue. A different report needs a new ID.

- Changing the editorial policy clears an issue's active remedy choice, even if the policy later returns to its earlier mode. History keeps the superseded choice.

- Resume the earliest open issue in an active scene, then the earliest chosen remedy awaiting follow-up. If the cited audio is missing or altered, ask for the exact bytes or a new report.

- A resolved issue can have one direct successor. A further correction can replace that successor only after it passes verification.

- After a replacement recording arrives, the producer can still keep the earlier take. That decision replaces the choice to regenerate and has its own reason and recheck.

- The script approval-status list omits the version for pending entries. Recorded decisions and actual approvals keep their versions.

## Notes

From #72: finding the issues that a change touches needs the maps of frames, not samples, so it must not decode audio. Cover layered mixes and a sound that was cut from the scene's own recording in the evals. The old release had to decode for those.

- The issue evals use the command facade with synthetic stereo fixtures, an injected clock, and an offline transport. The layer and reused-recording cases set a one-frame audio budget and assert zero decoded frames on both `run` and `apply`. The retake case links a locally imported replacement to the issue with `issue=`, before the later order and submit changes add provider delivery.
- The CUE-515 retake-authority eval still requires `needs` and `RUN_AUTHORITY_REQUIRED` for both an unrelated selection and an unrelated script edit. Its issue now cites a third, retained audition so those edits leave the cited recording alone. A CUE-527 eval separately keeps the issue on the selected recording and requires the earlier overlapping selection to fail at run with the issue named.
- The targeted CUE-521 through CUE-531 baseline run compiled and failed for every ID on the missing issue script interface. The five earlier issue-dependent evals still skip on the baseline help guard and become due when this change advertises `scene.add_issue`. A separate baseline probe confirmed the underlying layered edit operations and both stereo candidate sample expectations.
- The implementation uses recipe and placement frame maps in both preview and apply. Focused CUE-521 through CUE-531 and the CUE-466, CUE-467, CUE-484, CUE-515, and CUE-517 gates passed with CGO disabled and provider keys unset. The one-frame layer and reused-recording cases passed without decoding. An independent command-line smoke filed an issue and chose its remedy in one change, auditioned three independent alternatives, confirmed the applied samples matched the selected preview, and exercised verification and recheck. A second smoke cited a rendered mix, selected a linked replacement, returned to the earlier take, and verified the producer's choice to keep it.
## Provenance

- evals 2027-01-01T05:28:52.559039051Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=687 failing=29 passing=648
- audit 2027-01-01T05:29:25.102942654Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-01T05:45:12.430039712Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=695 failing=0 passing=690

## Audit

No findings; checked CUE-521, CUE-522, CUE-523, CUE-524, CUE-525, CUE-526, CUE-527, CUE-528, CUE-529, CUE-530, CUE-531
