---
module: cue
---

## Motivation

A defect moves from a report with evidence, through a choice of remedy, to a check of the result. #60 and #75 found the same path harder than it should be, because each step was a separate command with its own version to copy.

## Interface

- `scene.add_issue(id=, audio=, start_ms=, end_ms=, expected=, observed=, remedies=, recommend=, significant=)`. `remedies` is a list of names or a dictionary from names to reasons. Without it, an issue offers `edit`, `regenerate` and `accept`.
- `issue.choose(remedy, reason=)`. The producer's choice is `cue attest decision issue:ID REMEDY --reason TEXT`.
- `scene.candidate(label, edit=, issue=)`, `scene.set_edit(audio, issue=)` and `issue=` on every method that changes sound.
- `issue.verify("pass"|"fail", start_ms=, end_ms=, evidence=)`, `issue.audio`, `project.issues`, `project.issue(id)`.

## Added

### new:was-cue-060
An issue MUST keep the exact audio and range it was heard in, with what was expected and what was observed. That audio stays playable. A blank field, a range outside the audio, or an unknown remedy fails.

### new:was-cue-061
An open issue MUST show its remedies with the recommendation, who may choose, and the script that records the choice. Reporting or replaying an issue never chooses a remedy.

### new:was-cue-062
Under the delegated policy the agent MUST be able to choose a reversible local edit. A remedy marked as significant or as extra spending needs the producer. The consultative policy leaves every choice to the producer. The autonomous policy leaves none, apart from spending.

### new:was-cue-063
A choice MUST name one offered remedy and a reason, and hold for the issue as it is now. New evidence or a new policy asks for a new choice. Choosing `regenerate` orders nothing.

### new:was-cue-064
`issue.verify` MUST be about the committed result, with `start_ms` and `end_ms` on the clock of `scene.mix.render()`, over a range that contains the changed passage. For `accept` it is the audio and clock of the issue. Audio from a change that hasn't been applied, or from something else, fails. The issue gives the range to check on that clock.

### new:was-cue-065
A pass MUST close the issue, and a fail opens the choice again. Both keep their evidence. A new issue can replace a closed one with `supersedes=`. Neither one approves anything.

### new:was-cue-094
A change that alters audio under an open issue MUST name the issue and follow its chosen remedy, or it fails and lists the issues it touches. This covers every way of changing the sound, including moving it. `cue apply` MUST check this again, so an issue filed or reopened after the run also blocks the change. Changes elsewhere in the scene need nothing.

### new:was-cue-262
A producer's choice on an issue MUST also cover the edit that carries it out, or for `regenerate`, selecting the new take and going back to the old one. Anything else that the change edits needs its own choice.

### new:verification-lapses
When audio under a closed issue changes, the issue MUST ask for a new check of the affected range. A change that leaves that audio as it was doesn't reopen it.

### new:which-remedies-are-local
`regenerate` MUST count as extra spending. `edit` and `accept` are local, unless the issue lists them in `significant`. A remedy has to be applied before the change that carries it out, so a change that does both fails and says to apply the choice first.

### new:candidate-previews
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

## Notes

From #72: finding the issues that a change touches needs the maps of frames, not samples, so it must not decode audio. Cover layered mixes and a sound that was cut from the scene's own recording in the evals. The old release had to decode for those.
