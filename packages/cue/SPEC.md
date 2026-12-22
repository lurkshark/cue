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

## Decisions

- production-root: `init` accepts an existing empty directory and creates missing parent directories. Marker format version 1 stores opaque project and revision IDs.

- production-root: The `init` response gives a `next` invocation using the caller's destination path. At source intake, `next` describes the story import task in prose.
