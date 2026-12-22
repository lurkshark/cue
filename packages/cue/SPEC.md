---
depends_on: []
id_prefix: CUE
name: cue
---

# cue

## Specs

### CUE-001
init MUST create the named root and a versioned .cue/project.json marker, return distinct stable project and revision strings, then next MUST return those identities, stage source and guidance to import a story on every reopen. Refuse to overwrite an existing project or nonempty unrelated folder with PROJECT_EXISTS.

### CUE-002
next MUST find the closest marker from the physical caller directory upward, even during intake. An explicit project overrides discovery and names only that exact root. Missing markers return NO_PROJECT and an override example without creating anything.

### CUE-003
A corrupt, unreadable or symlinked marker or linked .cue directory MUST return INVALID_PROJECT without falling through or changing either project. Resolving a symlink to a valid project root itself is allowed.

### CUE-004
Import MUST store exact nonempty UTF-8 bytes from a caller-relative or absolute file, return source ref, digest and new revision, and show MUST return that text and digest after removal of the input. Preserve Unicode and line endings. Never execute source text.

### CUE-005
status MUST list source summaries in import order without bodies. A byte-identical repeated import to the same ID reuses its ref and revision. Reject changed bytes at that ID, invalid IDs, missing files and invalid UTF-8 with distinct actionable diagnostics and no partial write.

### CUE-006
next with a source and no answers MUST lead with the first creative question, naming the source, and explain how to supply adaptation intent before choosing any model. The same project scope rules as next apply to every project command.

## Decisions

- production-root: `init` accepts an existing empty directory and creates missing parent directories. Marker format version 1 stores opaque project and revision IDs.

- production-root: The `init` response gives a `next` invocation using the caller's destination path. At source intake, `next` describes the story import task in prose.

- story-catalog: Source digests use lowercase SHA-256 over the original bytes. Import returns `ref` and `digest`, show returns `text` and `digest`, and status exposes a `sources` array with a `ref` for each summary.

- story-catalog: When several sources are available, `next` starts with the first imported source and asks for a working title for its adaptation. It directs the caller to share adaptation intent in the producer conversation.
