# Changelog

## 1.0.0

2027-01-02. The first release.

### The language

- Python-style syntax: indentation, `def`, lambdas, lists, maps, strings with `{expressions}`
- `needs`: a function lists the services it uses. Built in are `Fs`, `Clock`, `Random` and `Env`, and `service` and `layer` make your own
- `provide` swaps a service for another layer, such as `MemFs` or `FixedClock(1000)`
- `fails`: a function lists its errors, and callers handle them with `?`, `??` or `try`
- `struct` and `match`, with guards and patterns inside patterns
- `race` and `parallel` run several things at once
- `import` for programs of more than one file
- `test` blocks that start without any service, and property tests that shrink a failure to the smallest input. Tests with branches try up to 100 orders

### The tools

- `nerve run`, `test`, `check`, `fmt`, `bytecode` and a prompt
- Checks for services, errors, names and types before anything runs
- A bytecode compiler and a virtual machine, and a tree-walker to compare it with
- A playground for the browser, a docs site, and a VS Code extension

### Changed since the last version before the release

- Code that is nested more than 200 levels deep, or an expression with more than 2,000 parts, is a syntax error. Before, a strange file could crash Nerve itself
- Files with a byte order mark work, and files that aren't UTF-8 give a clear error
- A list, map or struct that contains itself can be printed and compared. It prints as `[1, [...]]`
- `"a" * n`, `replace` and `join` stop with an error when the text would be longer than about a billion letters
- The smallest int, `-9223372036854775808`, can be written
- Strings inside `{...}` in a string can contain brackets, and a comment in there is an error. Before, it was left out without a word
- Errors in very long lines show only the part around the mistake
- `nerve test`, `check` and `fmt` take several files and folders. Before, `nerve test a.nrv b.nrv` only tested `b.nrv`
- An option that doesn't exist, or `-k` with a name that no test has, is an error with exit code 2
- `nerve fmt` can format `x? ?`
- A value or function with brackets over several lines can be typed at the prompt
- The playground stops programs that keep using more memory or printing, and its test button uses the sandbox for the code around the tests too
