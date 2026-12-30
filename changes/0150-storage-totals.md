---
module: cue
---

## Motivation

In a 27-scene production, `storage --verify` reported zero bytes while the project's render cache alone held about 405 MiB. The zero was right for what the command counts, the audio enrolled for recovery by saved copies, but it read as the total for the project. A director who wants to know what takes up space, or what can be cleared, needs the real total and what it is made of.

## Interface

`storage`, with or without `--verify`, also returns:

- `project_bytes`, the size of the selected project's own data.
- `usage`, which divides it into `recordings`, `voice_samples`, `sounds`, `edits_and_renders`, `playback`, `render_cache`, `recovery`, `catalog` and `other`.
- `guidance`, which says what the totals cover.

Existing fields stay as they are.

## Added

### new:storage-project-total
`project_bytes` MUST be the total size of the files in the selected project's `.cue` directory, and the parts in `usage` MUST add up to it. Every part is present, with zero if it is empty. A file that is stored under two names on disk is counted once. The total is a measurement at that moment, and a file that disappears while it is being measured doesn't make the command fail.

### new:storage-usage-parts
Each file MUST be counted in one part. `playback` holds review pages and saved auditions, `recovery` holds the shared recovery objects, and `render_cache` holds what `cache --clear` can remove. A file that Cue doesn't recognize is counted under `other` and never described as safe to delete.

### new:storage-scope-explained
`guidance` MUST say that `logical_bytes` and `distinct_objects` cover only audio enrolled by saved copies, and that zero there doesn't mean the project is empty. It says that saved copies, and files exported elsewhere, aren't part of `project_bytes`. If `render_cache` isn't empty, it names `cache --clear` as the way to free that space. `cue help storage` explains the same difference.

### new:storage-reads-only
`storage` MUST NOT change, create or remove a file, follow a symbolic link, or read outside the selected project's own data to compute these totals.

## Modified

## Removed

## Decisions

- storage-totals: There is no new cleanup command. The render cache is the only part that Cue can always rebuild, and it already has one.

## Notes

From issue #38. A cleanup preview and a scan of exported files are left out.

`Storage` in `project/storage.go` reads the `storage_members` table, which stays empty until a project is saved. In a small test project with 67 MB in `.cue`, the report was zero and the render cache held 39 MB. `cache` lists the cache files. `linkMedia` publishes files as hard links in `packages/store`, so a file can briefly have two names. File names start with their kind, such as `recording-`, `edit-`, `sound-` and `review-v2-`.
