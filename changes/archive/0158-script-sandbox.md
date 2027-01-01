---
module: script
phase: applied
run: 20261231T212844-840d0c0d8fc451acbad7dedf
---

## Motivation

Cue's scripts need limits on time, memory and reach that hold however a script is written. That code sits inside `cue`, where it can only be tested through whole commands. It knows nothing about audio or projects, so it gets a module of its own. `cue` uses it in the next change.

## Interface

The package runs one Starlark program or expression. The caller supplies:

- the source and a name for it
- the named values and operations that the script can use, each operation with a signature, a description, units, error codes, an example and whether it has an effect
- limits on source size, steps, time and memory
- a function that returns the source of a library, if libraries are allowed

It returns the value of an expression, or an error that holds the line, the operation, a message and the caller's own error if there was one. It can also list the declared operations. The caller can pause the clock and can add its own memory use to the budget. No type from the interpreter needs to appear in the caller's domain code.

## Added

### SCR-001
A script MUST reach only the values and operations that the caller supplies. It can't read files, the environment, the clock or the network, or load a library that the caller doesn't return.

### SCR-002
A failure MUST report the line in the named source, the operation and a message. An error that the caller's operation returned can still be recognized by the caller. A failure inside a library names the library.

### SCR-003
Passing a limit on source size, steps, time or memory MUST stop the script with an error that names the limit. Canceling the run stops it too. The process never crashes, and the next run starts clean.

### SCR-004
Everything a script holds MUST count toward its memory limit, including temporary copies, slices and comprehensions. Memory it no longer uses doesn't count, so a loop that builds and drops a large value succeeds if each value fits.

### SCR-005
One operation that asks for more memory than the limit, such as repeating a list, expanding a range or replacing text, MUST fail before it allocates. Joining an empty value or repeating a value once adds nothing when no copy is made.

### SCR-006
Time while the caller has paused the clock MUST NOT count toward the time limit.

### SCR-007
A script MUST be able to finish 50,000 passes of a loop within 15 seconds and default limits, where each pass looks up a dictionary value, compares it with the loop counter and adds two whole numbers.

### SCR-008
When the caller evaluates an expression, an operation that is declared to have an effect MUST be refused before it runs, also when a function in the expression calls it.

### SCR-009
An unknown attribute, operation or argument name MUST fail with the closest declared names of the same kind. A missing, repeated or wrongly typed argument names the operation and the argument.

## Modified

## Removed

## Decisions

- Collections visit the members they had when a loop started. A list that a script changes during its own loop fails, as Starlark requires.

- Default limits are 1 MiB of source, four million steps, 15 seconds, and 512 MiB of memory. Each zero-valued limit uses its default.

- Operations declare argument types in terms of script types or caller-declared object types. A missing optional argument is absent from the callback arguments. Object properties are declared operations with no arguments.

- Object identity uses type and a caller-supplied nonempty key, or pointer identity for objects without keys. Data remains opaque to the script.

- Source bytes are shared by the entry source and each distinct library loaded during an invocation. A repeated import uses the same initialized library within that invocation.

- The Go boundary rejects values past 256 levels of collection nesting, including cyclic collections. Starlark values can still contain cycles inside a script.

## Notes

Copy from `packages/cue/internal/hosted`: `memory*.go`, `limits.go`, `deadline.go`, `eval_policy.go` and the general parts of `object.go`, `registry.go`, `recipe.go` and `execute.go`. The change before this one deletes them there, so take them from the history (`git show`).

Fail-first: `CGO_ENABLED=0 go test ./packages/script/evals -count=1` compiled and failed for SCR-001 through SCR-009 with the unimplemented internal sandbox. The disposable implementation entry points are in `packages/script/internal/sandbox/sandbox.go`.

Implementation check: `CGO_ENABLED=0 go test ./packages/script/evals -count=3` passed. Additional probes verified repeated explicit keywords, effectful property access through `getattr`, and cancellation during a built-in range scan.

The inherited heap checkpoint uses process-wide Go runtime metrics. Allocation preflights and explicit caller reservations apply to each invocation. Concurrent Go allocation and collection can influence the heap checkpoint.
## Provenance

- evals 2026-12-31T21:32:53.142517141Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=31 failing=31 passing=0
- audit 2026-12-31T21:33:09.653880789Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2026-12-31T21:42:43.123413224Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=38 failing=0 passing=38

## Audit

No findings; checked SCR-001, SCR-002, SCR-003, SCR-004, SCR-005, SCR-006, SCR-007, SCR-008, SCR-009
