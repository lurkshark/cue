---
depends_on: []
id_prefix: CUE
name: cue
---

# cue

## Specs

### CUE-001
For an absent child of an existing directory, `cue init PATH` MUST return exit 0 with nonempty string fields `project` and `revision`, create a readable JSON object at PATH/.cue/project.json and leave an immediately discoverable production. Two creations MUST yield different project identities. Repeating init on that production MUST return nonzero with `error.code` equal to `PROJECT_EXISTS` and preserve its identity and revision.

### CUE-002
In a production awaiting its source, `cue next` MUST return exit 0 with the same `project` and `revision` as initialization, `stage` equal to `source`, a nonempty `guidance` string and `next_args` equal to ["import","source","PATH","--id","story"]. PATH is a placeholder for a file supplied by the agent. Reopening in a new invocation MUST preserve that result without advancing the project.

### CUE-003
For `next`, Cue MUST choose the closest .cue/project.json from the physical working directory upward, including the current directory. An inner intake MUST win over an outer one. A leading `--project PATH` MUST instead choose exactly that root, resolving relative PATH from the caller's directory, even inside a different project.

### CUE-004
When no marker exists, or an explicit root lacks a marker even when an ancestor has one, `next` MUST return nonzero with `error.code` equal to `NO_PROJECT` and an `error.hint` containing `--project`. When the selected marker contains malformed JSON it MUST instead return nonzero with `error.code` equal to `INVALID_PROJECT`. Neither failure may create a project, repair a marker or fall back to another production.

## Decisions
