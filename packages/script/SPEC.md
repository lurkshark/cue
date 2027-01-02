---
depends_on: []
id_prefix: SCR
name: script
---

# script

Runs a Starlark program or expression within strict limits, with only the values and operations that its caller supplies. It knows nothing about projects or audio.

## Specs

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

### SCR-010
Converting a value with more than 256 levels of nesting to text MUST fail with an error that names the operation and the limit. A value that contains itself still converts.

## Decisions

- script-sandbox: Collections visit the members they had when a loop started. A list that a script changes during its own loop fails, as Starlark requires.

- script-sandbox: Default limits are 1 MiB of source, four million steps, 15 seconds, and 512 MiB of memory. Each zero-valued limit uses its default.

- script-sandbox: Operations declare argument types in terms of script types or caller-declared object types. A missing optional argument is absent from the callback arguments. Object properties are declared operations with no arguments.

- script-sandbox: Object identity uses type and a caller-supplied nonempty key, or pointer identity for objects without keys. Data remains opaque to the script.

- script-sandbox: Source bytes are shared by the entry source and each distinct library loaded during an invocation. A repeated import uses the same initialized library within that invocation.

- script-sandbox: The Go boundary rejects values past 256 levels of collection nesting, including cyclic collections. Starlark values can still contain cycles inside a script.
