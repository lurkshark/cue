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

### CUE-007
answer MUST commit any valid subset atomically and return known fields and remaining questions. Reject unknown fields, duplicates and blank answers together. next MUST ask for the earliest missing required field, respect revisions of answers and offer integrated and layered strategy tradeoffs after creative intent.

### CUE-008
A missing editorial_policy MUST resolve to delegated. Offer consultative and autonomous explicitly. Changing mode, including after setup, requires a recorded producer choice and rationale via --reason TEXT. Reject invalid modes or missing rationale and show prior policy and current authority on reopen. A policy change preserves authored work.

### CUE-009
Preview MUST expose a readable Markdown bible and missing answers without persisting it. With all fields except optional policy answered, setup MUST freeze the preview as a versioned brief and create exactly one addressable opening draft 01 tied to the first source. Refuse incomplete setup, preserve authored content on repeat, and direct next to adaptation.

### CUE-010
Creating a voice MUST accept a narrator with just name and direction and retain optional character notes and provider voice ID independently. Expose stable ID and card revision and list summaries separately from dialogue.

### CUE-011
Updating a card MUST require the current content revision, retain its stable identity and unrelated cards, and change revision only on semantic differences. Reject missing or stale bases, empty direction and unknown fields without changing stored data.

## Decisions

- production-root: `init` accepts an existing empty directory and creates missing parent directories. Marker format version 1 stores opaque project and revision IDs.

- production-root: The `init` response gives a `next` invocation using the caller's destination path. At source intake, `next` describes the story import task in prose.

- story-catalog: Source digests use lowercase SHA-256 over the original bytes. Import returns `ref` and `digest`, show returns `text` and `digest`, and status exposes a `sources` array with a `ref` for each summary.

- story-catalog: When several sources are available, `next` starts with the first imported source and asks for a working title for its adaptation. It directs the caller to share adaptation intent in the producer conversation.

- producer-interview: Ask required questions in the order listed in Interface. `answer` returns an `answers` object keyed by field, and `answer` and `setup --preview` expose unresolved required questions in `remaining` as objects with `field` and `question`.

- producer-interview: `next` reports the effective mode in `policy` and its practical scope in `authority`. After a change it also reports the immediately preceding mode in `prior_policy` and the producer's rationale in `reason`.

- producer-interview: `setup --preview` and `show brief` return Markdown in `text`. `show brief` exposes the frozen brief's version in `brief_revision`, and the opening draft is discoverable in `status.scenes` by `ref` and readable with `show scene:01`, which exposes its `ref`, `source`, and `draft` status.

- producer-interview: Answers may be recorded before the first source import. Repeating the same answers reuses the current content revision.

- producer-interview: Subsequent creative answers appear in previews. The original frozen Markdown remains available through `show brief` and `next` reports the live policy.

- voice-cards: Voice imports and `show voice:ID` return the stable `ref` and the card's `voice_revision` alongside the project's `revision`. The show response exposes the card fields at the top level.

- voice-cards: `status.voices` lists summaries in import order with `ref` and `voice_revision`. Full direction is available through `show voice:ID`.

- voice-cards: A new card may include `--base`. When supplied, it must match the current project revision. A card's `voice_revision` is the project revision that last changed that card.

- voice-cards: Card fields use exact JSON keys and string values. Duplicate keys are invalid. Omitted and empty optional strings represent the same card content.
