---
fixes:
    - SCR-003
module: script
phase: applied
run: 20270102T001508-ad5446ae3edf6988c3a00449
---

## Motivation

A script that builds a value by wrapping it in a loop can end the whole Cue process when it prints that value or puts it in an error message. Over MCP the agent loses its server along with every other call. SYSTEM.md asks for a script that runs out of a limit to fail with a useful error.

## Interface

Text conversion follows the nesting limit that results already have. `str`, `repr`, `%`, `format`, `print` and `fail` fail on a value with more than 256 levels of collections. The script gets an ordinary error on its own line, and the next run starts clean.

## Added

### SCR-010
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

Fail-first verification with CGO disabled reproduced the SCR-003 stack overflow in a child process with a 2 MiB stack. The SCR-010 evals accepted 256 collection levels, but at 257 `str`, `repr`, `%`, `format` and `print` returned successfully and `fail` rendered its argument. Self-referential lists and dictionaries converted successfully.

The current Starlark dialect rejects the built-in `set` in both `Run` and `Eval`, and the public Go boundary has no set representation. The public evals cover lists, tuples and dictionaries. The implementation can cover the existing set traversal in `packages/script/internal/sandbox/memory_text.go`. The same file owns the text preflight for the tested operations, and `packages/script/internal/sandbox/memory_syntax.go` owns `%` operand dispatch. Both files are implementation-writable.

`fireweed verify --quick` passed with CGO disabled. Additional public API checks confirmed the boundary with empty collections and cyclic paths, empty format specifiers, keyed interpolation, and `%=`.

## Provenance

- evals 2027-01-02T00:17:41.956338306Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=8166530e0229b7590dd653f9fa89410297de4d1dc86a99a4be123a7c6c8208a6 tests=50 failing=9 passing=41
- audit 2027-01-02T00:18:04.799031044Z agent=codex-gpt-6-3-astra-high delivery=host fireweed=0.3.2 playbook=d07165ee60a1dfc33c7fb7539847425d0d782bf03907a858ad0efd72bb5ac5e3 tests=0 failing=0 passing=0
- impl 2027-01-02T00:22:59.501868359Z agent=codex-gpt-6-2-sol-high delivery=host fireweed=0.3.2 playbook=207a5c2f00b27912675d61410b96197c1266336521f13d85cf071b47c901ffad tests=1263 failing=0 passing=1263

## Audit

No findings; checked SCR-010, SCR-003
