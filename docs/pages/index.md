# Nerve

Nerve is a small language where every function says what it touches.

It reads like Python. The difference is in the first line of a function. If the function reads a file, looks at the clock, uses randomness or reads an environment variable, that line says so. If the function can fail, the line says how.

```python sizes.nrv
def page_size() -> int needs Fs:
    text = Fs.read_text("page_size.txt") ?? ""
    return parse_int(text) ?? 25

test "reads the page size from a file":
    provide MemFs:
        Fs.write_text("page_size.txt", "50") ?? nil
        assert page_size() == 50

test "uses 25 when there is no file":
    provide MemFs:
        assert page_size() == 25
```

```text nerve test sizes.nrv
sizes.nrv
  PASS  reads the page size from a file 9µs
  PASS  uses 25 when there is no file 4µs
2 passed, 0 failed in 257µs
```

`needs Fs` says that `page_size` uses the file system. Because that is written down, a test can swap the file system for another one: `provide MemFs:` gives it an empty one in memory, so the test never touches your disk.

## What you get from it

- **You can trust the first line.** A function without `needs` only works with what you pass it. Nerve checks this before the program runs, in every file.
- **Tests can't reach the real world by accident.** A test starts without files, clock, randomness or environment. It has to `provide` each one it uses.
- **Errors can't be forgotten.** A function lists its errors with `fails`, and code that calls it must do something about them.
- **Rare bugs show up.** Nerve can [make up inputs](tests.md#property-tests) for a test, and [try many orders](branches.md#tests-try-many-orders) for code that does several things at once. When a test fails, it shows the smallest input that breaks it, or the order in which things went wrong.

## Where to start

- [Install and run](start.md) takes a few minutes and ends with your first test.
- [The basics](basics.md) covers the everyday parts, with a list of what is different from Python.
- [Services](services.md) and [Errors](errors.md) explain the two ideas that make Nerve different.
- [Built-in functions](builtins.md), [Methods](methods.md) and [Built-in services](builtin-services.md) list everything that comes with the language.

Nerve is young. It is good for learning and for small programs, and it has no packages and no network service yet.

Every program on these pages is run by the project's tests, and the output below it is what it really printed.
