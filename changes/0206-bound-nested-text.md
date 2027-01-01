---
module: script
fixes:
  - SCR-003
---

## Motivation

A script that builds a value by wrapping it in a loop can end the whole Cue process when it prints that value or puts it in an error message. Over MCP the agent loses its server along with every other call. SYSTEM.md asks for a script that runs out of a limit to fail with a useful error.

## Interface

Text conversion follows the nesting limit that results already have. `str`, `repr`, `%`, `format`, `print` and `fail` fail on a value with more than 256 levels of collections. The script gets an ordinary error on its own line, and the next run starts clean.

## Added

### new:bound-nested-text
Converting a value with more than 256 levels of nesting to text MUST fail with an error that names the operation and the limit. A value that contains itself still converts.

## Modified

## Removed

## Decisions

## Notes

Reproduced at `395386e`. This ends the process with a Go stack overflow after about a second. `repr(x)`, `"{}".format(x)` and `print(x)` do the same.

```python
x = []
for i in range(100000):
    x = [[[[[[[[[[[[[[[[[[[[x]]]]]]]]]]]]]]]]]]]]
y = str(x)
```

`report(x)` already fails correctly with "exceeds 256 levels of nesting". The recursion starts in `packages/script/internal/sandbox/memory_text.go`, where `value` and `elements` measure the text. A limit there stops the conversion before Starlark's own recursion begins. Cover lists, tuples, dictionaries and sets, and `"%s" % x` and `fail(x)`. Comparing nested values and using nested tuples as dictionary keys already end without a crash.

Test the crash in a child process, so that a failure doesn't end the test run.
