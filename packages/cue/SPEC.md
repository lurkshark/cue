---
depends_on:
    - audio
    - providers
    - store
id_prefix: CUE
name: cue
---

# cue

## Specs

### CUE-001
`cue init PATH` MUST create the folder and its project marker, and return its `project` and `revision`. It refuses an existing project, or a folder that isn't empty, with `PROJECT_EXISTS` and changes nothing.

### CUE-002
A command MUST use the project named by `--project PATH`, or else the nearest marker at or above the caller's directory. `--project` names an exact root and never searches above it. Without a project, a command that needs one fails with `NO_PROJECT`, shows how to use `--project` and creates nothing.

### CUE-003
A marker that is corrupt, unreadable or a link, or a `.cue` directory that is a link, MUST fail with `INVALID_PROJECT`. Cue doesn't fall back to a project further up, and changes neither. A link to a valid project root works.

### CUE-018
`cue help` MUST work outside a project and in a broken one, and list exactly the commands that work in `usage`, one line each. `cue help NAME` and `cue NAME --help` return the same page. An unknown topic fails with `USAGE` and suggests the closest names.

### CUE-215
A command that finds the catalog in use MUST wait up to 20 seconds and succeed if it becomes free. After that it changes nothing and returns `CATALOG_BUSY` with a hint to retry. A damaged or inaccessible catalog MUST return a different code.

### CUE-224
A project whose format differs from the one this version writes MUST make every command that opens it fail with `PROJECT_FORMAT` and state both formats. That includes projects from earlier releases. No file changes, no provider is contacted and help still works.

### CUE-325
`cue --version` MUST print one JSON object with `product`, `version`, `build`, `os` and `arch`, and `commit` when the program has one recorded. It works outside a project, in a broken one and without a writable directory.

### CUE-326
These values MUST come only from the program itself. `build` is `release` for an unmodified stable release tag and `development` for anything else. Without a recorded version, `version` is `unknown`. The current directory, its Git repository and the network have no effect.

### CUE-382
In a new project, `cue next` MUST return the `project` and `revision` that `cue init` returned, and say that the project needs a story. It returns the same answer each time and changes nothing.

### CUE-383
A name that isn't a command MUST fail with `USAGE` and list the commands that work. A command from an earlier release gets the same answer as any other unknown name.

## Decisions

- document-exchange: Export requires an existing destination directory. Direct paths and the standard macOS `/tmp` and `/var` aliases are accepted.

- transcript-evidence: Segment ranges may meet at a boundary. Estimate cue timing by the positions of aligned words within each segment, and center omission playback on the surrounding transcript words.

- transcript-evidence: Rank estimated excerpts by mapped speech duration with a penalty for segments shared by different speakers and for authored overlap. Break score ties in cue order.

- term-reels: Estimate each occurrence from the transcript words aligned to that phrase's position, including substitutions. An occurrence with no usable aligned frames remains untimed.

- stage-performance: A raw issue can be ambiguous when the active edit contains multiple occurrences of its cited interval. If a proposed repair changes only one occurrence, ask which occurrence the issue refers to before applying the repair.

- verified-anchors: A point follows the first original frame at or after its time and must identify a frame before EOF. A line span can end at rounded-up EOF and includes the exact final frame.

- layered-dialogue: A gap on a confirmed line's start shifts that line, and a gap on its end follows the line. Tail silence follows the later of dry dialogue end and the final treated layer frame.

- spend-policy: A known-rate grant requires a reservation at least as large as the quoted estimate. The larger suggested hold remains advisory. The project must have a positive limit and enough available funds for the requested reservation when the grant is issued.

- settle-charges: OpenRouter billing accepts a JSON number or a string using JSON number syntax, including decimal exponent notation. Both the charge and the confirmed project total must fit in signed 64-bit micros.

- fal-terminal-states: If multiple attempts tied to the same regeneration choice deliver recordings, the first verified delivery remains linked to that choice. Each later delivery remains available as a separate take.

- loudness-report: Loudness is saved with the render and excluded from artifact and delivery identities, so measuring an existing master does not create a second delivery for it.

- start-over: @spec(CUE-018) Release packaging reads `usage` from `cue help` and looks for the line `cue init PATH`.

- start-over: @spec(CUE-224) New projects write marker format 2 and SQLite catalog format 7. Init creates the catalog before publishing the marker.
