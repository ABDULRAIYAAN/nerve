# Roadmap

How Nerve got to 1.0. Each item was one build, and only checked off when it had
tests and every older test still passed.

## Done

- [x] Lexer with Python-style indentation, strings with `{interpolation}`, comments
- [x] Parser: functions, if/elif/else, while, for, lists, maps, operators, assignment
- [x] Tree-walking interpreter with closures, strict booleans and overflow checks
- [x] `test "name":` blocks, `assert` that shows both sides, `nerve test` runner
- [x] Services and layers: `needs`, `provide`, `Fs`, `Clock`, `Random`, `Env`
- [x] Errors: `fails`, `fail`, `?`, `??`, `try`, `.name` / `.message`
- [x] Checker: needs, fails, undefined names (with "did you mean"), break/return placement
- [x] Runtime type checks for annotated parameters and return values
- [x] Property tests: `test "name" for x in ints(0, 1000):` with generators (`ints`, `floats`, `bools`, `strs`, `lists`, `one_of`), shrinking to the smallest failing input, and `--seed` / `--cases` to replay
- [x] Lambdas: `lambda x: x * 2`, so `xs.map(lambda x: x + 1)` works
- [x] User-defined services: `service Mailer:` with operation signatures, `layer FakeMailer for Mailer:` implementations with state, arguments and their own `needs`, and `provide FakeMailer as mail:` to look inside a layer in a test
- [x] Structs: `struct User:` with typed fields and defaults, `User(name="Ada", age=36)`, field access and update, named arguments for functions too
- [x] `match` with literal, `|`, capture, struct, error-name and `_` patterns, plus `if` guards
- [x] Interactive REPL: `nerve` with no file, `:reset` and `:quit`
- [x] Browser playground: Nerve compiled to WebAssembly with a sandboxed file system and a step limit, all examples built in (`go run ./playground/gen`)
- [x] Static type checking: parameters, returns, struct fields, operators, conditions and loops, reporting only what is certain
- [x] Modules: `import config` and `from config import page_size` from `.nrv` files in the same folder, with needs/fails/type checks across files and import-loop detection
- [x] `nerve fmt`: one standard style (4-space indents, operator and comma spacing, at most two blank lines), keeping comments, with `--check` for CI
- [x] VS Code extension (`editors/vscode/`): highlighting including `{interpolation}`, auto-indent, folding, comments
- [x] Bytecode compiler and stack VM, 1.9x to 5.1x faster than the tree-walker on the six programs in `bench/`. It is the default; `--engine tree` picks the tree-walker, and `nerve bytecode` shows the compiled code
- [x] Structured concurrency: `race` and `parallel` blocks in both engines, with `do:` for branches of several steps. Tests try up to 100 orders picked from the seed and explain the one that fails; `FixedClock` time passes only when every branch is asleep
- [x] Docs site (`docs/`): a guide, every built-in function, method and service, the command line, syntax and error messages. Every sample is run by a test, and programs of one file open in the playground
- [x] 1.0: fuzz tests for every stage, limits on nesting and memory, a README whose samples are tested, one way to give options to every command, and a changelog

## Next

Nothing. 1.0 is finished.

## Ideas for later

Small things, none of them promised:

- `nerve check` could warn about a variable or import that is never used
- The VS Code extension could run `nerve check` and underline the mistakes
- Going back through earlier lines with the arrow keys at the prompt

## Needs Raiyaan (skip in daily builds)

- [ ] Host the browser playground and the docs on Vercel: import the repo at vercel.com/new (vercel.json has the settings), then link the address from the README. The docs go online with it, at `/docs`
- [ ] Make the release official: `git tag v1.0.0 && git push origin v1.0.0`. Until then `go install ...@latest` installs the newest commit. Go keeps a tag for ever, so do it when you are happy with 1.0
