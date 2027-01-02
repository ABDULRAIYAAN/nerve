# Nerve

**A small language where every function says what it touches.**

Nerve looks like Python, but a function that reads a file, checks the clock, uses randomness or reads an environment variable has to say so in its signature. Errors are part of the signature too. Because of that, any test can swap the real world for a fake one in one line, and the checker catches mistakes before your code runs.

```python page_size.nrv
def page_size() -> int needs Fs:
    text = Fs.read_text("page_size.txt") ?? ""
    return parse_int(text) ?? 25

test "reads the page size from a file":
    provide MemFs:
        Fs.write_text("page_size.txt", "50") ?? nil
        assert page_size() == 50
```

`provide MemFs:` gives the test an empty in-memory file system, so it never touches your real disk.

**[Read the docs](docs/pages/index.md)**: a guide from your first program to race and parallel, and a page for every built-in function, method and service.

## Why

In most languages any function can quietly read files, call the network or check the time. That makes code hard to test and hard to trust, especially code written fast or written by an AI. Nerve makes those effects visible:

- **`needs`**: a function lists the services it uses (`Fs`, `Clock`, `Random`, `Env`, or your own). Calling a function that needs `Fs` from one that doesn't declare it is a check error.
- **Your own services**: declare `service Mailer:` with its operations, write a real `layer` and a fake one, and swap them in tests.
- **`provide`**: swap in a different implementation (a layer) for a block of code: `MemFs`, `FixedClock(1000)`, `SeededRandom(42)`, `FakeEnv({...})`.
- **Hermetic tests**: a test starts with no services at all. If it touches `Fs` without a `provide`, Nerve stops and tells you which layer to use.
- **`fails`**: a function lists the errors it can fail with. Callers must handle them with `?` (pass it up), `??` (use a fallback) or `try` (look at the error).
- **Property tests**: `test "name" for x in ints(0, 1000):` runs a test with many generated inputs and shrinks a failure to the smallest example.
- **`race` and `parallel`**: run several things at once. Tests try many orders, and a failing order can be repeated with its seed.
- **Type checking before it runs**: types you write (parameters, return types, struct fields) are checked along with what Nerve can see for itself, like literals. It only reports what it is sure of, so valid code is never rejected.
- **Clear errors**: every problem points at the exact line and says how to fix it.

Without `needs Fs`, for example:

```python forgot.nrv
def page_size() -> int:
    text = Fs.read_text("page_size.txt") ?? ""
    return parse_int(text) ?? 25
```

```text nerve check forgot.nrv
check error: page_size() uses Fs, but its signature doesn't say so. Add `needs Fs` after the parameters
  --> forgot.nrv:2:12
   |
 2 |     text = Fs.read_text("page_size.txt") ?? ""
   |            ^
1 problem found in forgot.nrv
```

## Install

You need [Go](https://go.dev/dl/) 1.22 or newer.

```sh
go install github.com/ABDULRAIYAAN/nerve/cmd/nerve@latest
```

Or build from source:

```sh
git clone https://github.com/ABDULRAIYAAN/nerve && cd nerve
go build -o nerve ./cmd/nerve
```

## Use

```sh
nerve                             # a prompt: type code, see results
nerve run examples/hello.nrv      # check a program, then run it
nerve test examples               # run every test block in a folder
nerve test examples -k token      # only tests with "token" in their name
nerve test examples --seed 42     # the same inputs and orders every time
nerve check examples              # find mistakes without running anything
nerve fmt examples                # rewrite files in the standard style
nerve bytecode examples/hello.nrv # show what a program compiles to
```

`test`, `check` and `fmt` take any number of files and folders, and use the current folder if you give none. `nerve fmt --check` only lists the files it would change. The [command line page](docs/pages/cli.md) has every option.

`run` and `test` compile a program to bytecode and run it on a virtual machine. Add `--engine tree` to walk the syntax tree instead; it is slower and gives the same results.

## A tour

### Basics

```python basics.nrv
name = "Nerve"
print("Hello from {name}!")  # strings can hold {expressions}

def fib(n: int) -> int:  # types are checked when it is called
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)

scores = {"ada": 91, "grace": 99}  # maps keep insertion order
for who in scores:
    print(who, scores[who])

xs = [3, 1, 2]
xs.sort()
xs.push(4)
print(xs.map(fib), sum(xs), "ell" in "hello")
print(xs.filter(lambda x: x % 2 == 0))  # lambdas for short functions
```

```text nerve run basics.nrv
Hello from Nerve!
ada 91
grace 99
[1, 1, 2, 3] 10 true
[2, 4]
```

Conditions must be `true` or `false`: `if 0:` is an error, not a silent "false". Integers that overflow stop the program instead of wrapping around.

### Structs and match

```python users.nrv
struct User:
    name: str
    age: int = 0  # fields can have defaults

ada = User("Ada", 36)
tim = User(name="Tim")  # or name the fields
tim.age += 1

def describe(value) -> str:
    match value:
        case 0:
            return "zero"
        case 1 | 2 | 3:
            return "a small number"
        case User(name=n, age=a) if a >= 18:
            return "{n}, an adult"
        case User(name=n):
            return "{n}, under 18"
        case NotFound:  # an error with this name
            return "a missing thing"
        case _:
            return "something else"

for value in [ada, tim, 2, "two"]:
    print(describe(value))
```

```text nerve run users.nrv
Ada, an adult
Tim, under 18
a small number
something else
```

A lowercase name in a pattern captures the value (`n`, `a`), a capitalized one matches a struct or an error by name, and `_` matches anything. Pair `match` with `try` to handle each error differently: `match try find(users, "Grace"):`. Named arguments work for your own functions too: `area(w=3, h=2)`.

### Type checking

Nerve doesn't make you write types, but the ones you write are checked before anything runs:

```python sum.nrv
def add(a: int, b: int) -> int:
    return a + b

print(add(1, "2"))
print("total: " + add(1, 2))
```

```text nerve check sum.nrv
type error: add() expects b to be int, but this is str
  --> sum.nrv:4:14
   |
 4 | print(add(1, "2"))
   |              ^
type error: can't use '+' on str and int. To join text and a value, use "{value}" inside the string, or str(value)
  --> sum.nrv:5:17
   |
 5 | print("total: " + add(1, 2))
   |                 ^
2 problems found in sum.nrv
```

It also catches a misspelt struct field, a wrong return type, a condition that isn't true or false, and a loop over something that isn't a list. When a type can't be known for sure (a variable that holds an int in one place and a str in another), Nerve stays quiet.

### Services and layers

| Service | Operations | Layers |
|---|---|---|
| `Fs` | `read_text`, `write_text`, `append_text`, `exists`, `delete`, `list` | `RealFs`, `MemFs` |
| `Clock` | `now`, `sleep` | `SystemClock`, `FixedClock(ms)` |
| `Random` | `int`, `float`, `choice`, `shuffle` | `SystemRandom`, `SeededRandom(seed)` |
| `Env` | `get` | `RealEnv`, `FakeEnv(map)` |

`nerve run` provides the real layers to your program. Tests get none until they `provide` them.

```python tokens.nrv
def is_expired(created_ms: int, ttl_ms: int) -> bool needs Clock:
    return Clock.now() - created_ms > ttl_ms

test "a token expires after its ttl":
    provide FixedClock(1000):
        created = Clock.now()
        assert is_expired(created, 500) == false
        Clock.sleep(600)  # moves the fixed clock forward instantly
        assert is_expired(created, 500)
```

### Your own services

A service lists operations without code. A layer implements them. A layer can hold state, take arguments, and need other services itself.

```python mail.nrv
service Mailer:
    def send(to: str, text: str) fails Bounced

# the real one writes to an outbox file, so it needs Fs
layer FileMailer for Mailer needs Fs:
    def send(to, text) fails Bounced:
        if not to.contains("@"):
            fail Bounced("bad address {to}")
        Fs.append_text("outbox.txt", "to: {to}\n{text}\n\n") ?? nil

# the fake one remembers what it sent; every provide gets a fresh one
layer FakeMailer for Mailer:
    sent = []
    def send(to, text) fails Bounced:
        sent.push(to)

def send_welcome(email: str) needs Mailer:
    Mailer.send(email, "Welcome!") ?? nil

test "welcome mail is sent":
    provide FakeMailer as mail:  # `as` lets the test look inside the layer
        send_welcome("ada@example.com")
        assert mail.sent == ["ada@example.com"]

provide MemFs, FileMailer:  # FileMailer needs Fs, so give it one here
    send_welcome("grace@example.com")
```

The checker makes sure every layer implements every operation with the right parameters, that a layer only fails with errors its service lists, and that whatever a layer needs is provided next to it. See `examples/services.nrv` for a layer that takes arguments.

### Modules

Split a program into files. `import pricing` loads `pricing.nrv` from the same folder. With the `pricing.nrv` from `examples/modules/`:

```python shop.nrv
import pricing  # use as pricing.subtotal(...)
from pricing import Item  # or bring names in directly

total = pricing.with_tax(pricing.subtotal([Item("coffee", 12.5, 2)]))
print(total)
```

```text nerve run shop.nrv
26.5
```

Every check works across files: calling `pricing.parse_qty()` without handling its `BadQty` error is a check error, and so is calling an imported function that needs `Fs` from one that doesn't declare it. Import services and layers with `from`, so `provide` can use them. An import loop (a imports b, b imports a) is an error.

### Errors

```python account.nrv
def withdraw(balance: int, amount: int) -> int fails TooMuch, BadAmount:
    if amount <= 0:
        fail BadAmount("amount must be positive, got {amount}")
    if amount > balance:
        fail TooMuch("can't take {amount} from {balance}")
    return balance - amount

def twice(balance: int, amount: int) -> int fails TooMuch, BadAmount:
    after = withdraw(balance, amount)?  # ? passes the error up
    return withdraw(after, amount)?

print(withdraw(100, 300) ?? 0)  # ?? uses a fallback
print(withdraw(5, 9) ?? withdraw(9, 5) ?? 0)  # fallbacks can fail too

r = try twice(70, 50)  # try hands you the error to look at
if is_error(r):
    print(r.name, r.message)
```

```text nerve run account.nrv
0
4
TooMuch can't take 50 from 20
```

Leaving a failing call unhandled, or passing up an error your signature doesn't list, is a check error.

### Tests

Tests are blocks next to the code. This `page_count` has a bug: it rounds down, so a partly full last page is lost. A failing assert shows both sides:

```python pages.nrv
def page_count(rows: int) -> int:
    return rows / 25

test "all rows fit on the pages":
    assert page_count(30) * 25 >= 30
```

```text nerve test pages.nrv
pages.nrv
  FAIL  all rows fit on the pages
        assertion failed: 25 >= 30 is false
          --> pages.nrv:5:5
           |
         5 |     assert page_count(30) * 25 >= 30
           |     ^
0 passed, 1 failed in 171µs
```

### Property tests

It is easy to miss a bug like that: with 50 rows instead of 30, the test passes. Instead of picking inputs by hand, let Nerve generate them. It tries 100 inputs. When one fails, it shrinks it to the smallest input that still fails, and prints a command to replay the exact run:

```python pages.nrv
def page_count(rows: int) -> int:
    return rows / 25

test "all rows fit on the pages" for rows in ints(0, 1000):
    assert page_count(rows) * 25 >= rows
```

```text nerve test pages.nrv --seed 7
pages.nrv
  FAIL  all rows fit on the pages
        failed on input 1 of 100
        smallest failing input: rows = 1
        (shrunk from rows = 494 in 9 steps)
        replay: nerve test pages.nrv -k "all rows fit on the pages" --seed 7
        assertion failed: 0 >= 1 is false
          --> pages.nrv:5:5
           |
         5 |     assert page_count(rows) * 25 >= rows
           |     ^
0 passed, 1 failed in 201µs
```

| Generator | Makes |
|---|---|
| `ints(lo, hi)` | whole numbers from lo to hi, shrinking toward 0 |
| `floats(lo, hi)` | numbers from lo to hi |
| `bools()` | true or false |
| `strs(max_len)` | short text, shrinking toward "" |
| `lists(gen, max_len)` | lists of values from gen, shrinking by removing and shrinking items |
| `one_of(list)` | one of the given values |

Use several inputs at once with commas: `for rows in ints(0, 10000), per_page in ints(1, 100):`. Change how many inputs are tried with `--cases 500`.

### Race and parallel

Each line in a `parallel` or `race` block is a branch, and the branches run at the same time:

```python news.nrv
service Web:
    def get(site: str) -> str

def front_page() -> list needs Web:
    parallel:  # wait for all branches
        world = Web.get("world")
        sport = Web.get("sport")
    return [world, sport]

def fastest() -> str needs Web:
    race:  # the first to finish wins, the others are cancelled
        return Web.get("world")
        return Web.get("mirror")

def get_within(site: str, ms: int) -> str needs Web, Clock fails TooSlow:
    race:
        return Web.get(site)
        do:  # `do:` puts several steps in one branch
            Clock.sleep(ms)
            fail TooSlow("{site} took more than {ms} ms")
```

- A block never leaves anything running behind it. When a branch leaves the block with `return`, `fail` or `?`, the others are cancelled.
- Branches share the variables of the function they are in. Two branches of a `parallel` can't change the same variable, or read one that another branch changes: that is a check error, because the result would depend on which is faster. `total += ...` in several branches is fine.
- `needs` and `fails` work as usual: a function must list what its branches touch and the errors they pass up.
- Branches take turns. One runs at a time, and it keeps going until it calls a service, so nothing can get in between two lines that don't call one. Time spent in `Clock.sleep` overlaps. Heavy calculations don't get faster, because they still share one processor core.

In tests, a `FixedClock` only moves when every branch is asleep, so a test of a 90 ms wait takes no time and always gives the same answer:

```python news_test.nrv
from news import Web, front_page

layer SlowWeb(delays: map) for Web needs Clock:
    def get(site) -> str:
        Clock.sleep(delays[site])
        return "news from {site}"

test "takes as long as the slowest site":
    provide FixedClock(0), SlowWeb({"world": 90, "sport": 60}):
        front_page()
        assert Clock.now() == 90
```

Bugs in code like this tend to show up once in a hundred runs. So Nerve runs a test with branches 100 times, mixing the turns differently each time. Here two visitors arrive at once:

```python visits.nrv
def add_visit() needs Fs:
    count = parse_int(Fs.read_text("visits.txt") ?? "0") ?? 0
    Fs.write_text("visits.txt", "{count + 1}") ?? nil

test "two visitors at once":
    provide MemFs:
        parallel:
            add_visit()
            add_visit()
        assert (Fs.read_text("visits.txt") ?? "") == "2"
```

```text nerve test visits.nrv --seed 7
visits.nrv
  FAIL  two visitors at once
        failed in order 1 of 100
        replay: nerve test visits.nrv -k "two visitors at once" --seed 7
        what happened, in order:
          the branch on line 8 calls Fs.read_text (line 2)
          the branch on line 9 calls Fs.read_text (line 2)
          the branch on line 8 calls Fs.write_text (line 3)
          the branch on line 9 calls Fs.write_text (line 3)
        assertion failed: "1" == "2" is false
          --> visits.nrv:10:9
            |
         10 |         assert (Fs.read_text("visits.txt") ?? "") == "2"
            |         ^
0 passed, 1 failed in 295µs
```

Both read the old number before either wrote the new one, so one visit is lost. The order depends only on the seed, so the same seed fails the same way every time. Tests that wait for the real clock or use the real disk run once. See `examples/concurrency.nrv`.

## Speed

Nerve has two engines. The tree-walker follows the syntax tree directly and is the reference for what a program means. The VM first compiles the program to instructions for a stack machine, which saves looking up every name again and again. Here is `add.nrv` and what `nerve bytecode add.nrv` prints for it (source line, instruction number, instruction):

```python add.nrv
def add(a, b):
    return a + b

print(add(1, 2))
```

```text nerve bytecode add.nrv
top level
   1     0  closure        add
         1  set global     add
   4     2  global         print
         3  global         add
         4  const          1
         5  const          2
         6  call           2
         7  call           1
         8  discard
         9  end

add(a, b)
   2     0  local          a
         1  local          b
         2  add
         3  return
   1     4  end
```

Time to run the programs in `bench/`, compiling included. These are medians of five runs on a 2-core Intel Xeon cloud machine with Go 1.27.5, measured on 2027-01-01:

| Program | Mostly tests | Tree-walker | VM | Faster |
|---|---|---|---|---|
| `calls.nrv` | function calls | 5.97 ms | 1.16 ms | 5.1x |
| `loops.nrv` | loops and arithmetic | 12.70 ms | 4.53 ms | 2.8x |
| `primes.nrv` | lists | 10.31 ms | 3.63 ms | 2.8x |
| `shapes.nrv` | structs and `match` | 9.50 ms | 3.82 ms | 2.5x |
| `closures.nrv` | lambdas, `map`, `filter` | 6.14 ms | 2.46 ms | 2.5x |
| `words.nrv` | maps and text | 4.51 ms | 2.33 ms | 1.9x |

Measure it on your computer with `go test ./internal/interp -run xxx -bench Engines`.

To keep the engines the same, the tests run every example, every interpreter test and 4,000 randomly written programs on both, and compare the output, the errors and where they point, the test results and the number of steps. There are also fuzz tests that change programs word by word and look for anything that crashes Nerve or makes the engines disagree:

```sh
go test ./internal/interp -run xxx -fuzz FuzzPrograms
go test ./internal/parser -run xxx -fuzz FuzzParse$
```

## Editors

`editors/vscode/` is a VS Code extension with syntax highlighting, auto-indent after `:`, folding and comment toggling for `.nrv` files. See its README to install it.

## Documentation

The pages in `docs/pages/` are Markdown, so you can [read them on GitHub](docs/pages/index.md). `go run ./docs/gen` turns them into a website in `docs/dist/`, with a search box, that works without a server: open `docs/dist/index.html`.

Every program in the docs and in this README is run by the tests, on both engines, and what it prints is compared with the page. The tests also fail when a built-in, method, service, layer, keyword or command isn't documented. After a change that prints something else, `go test ./docs -update` writes the new outputs into the pages and this file.

## Playground

`playground/` holds a browser version of Nerve, compiled to WebAssembly, with every example built in. Build it with `go run ./playground/gen` and serve `playground/dist/`. The docs are built into `playground/dist/docs/`, and programs in them that fit in one file have a link that opens them in the playground. In the playground the file system is in memory, and a program that never ends or keeps using more memory is stopped, so nothing touches the visitor's computer.

## How it works

Nerve is written in Go with no dependencies.

| Stage | Package | What it does |
|---|---|---|
| Loader | `internal/loader` | Reads a file and everything it imports, in dependency order, and finds import loops |
| Lexer | `internal/lexer` | Turns text into tokens, tracking indentation to emit `indent` and `dedent` |
| Parser | `internal/parser` | Recursive descent with precedence climbing, builds the syntax tree |
| Checker | `internal/check` | Verifies `needs`, `fails`, layers, names and placement before anything runs |
| Type checker | `internal/types` | Follows the types it can be sure of and reports mismatches; unknown never errors |
| Compiler | `internal/bytecode` | Turns the tree into stack-machine instructions; finds out where each variable lives |
| VM | `internal/interp/vm.go` | Runs the instructions, with one stack for all values and one frame per call |
| Tree-walker | `internal/interp/interp.go` | Runs the tree directly; the reference the VM is compared with |
| Scheduler | `internal/interp/branches.go` | Runs the branches of `race` and `parallel`, for both engines: decides whose turn it is, and when time moves |
| Services | `internal/interp/layers.go` | The built-in layers, looked up in a stack of `provide` frames |
| Property tests | `internal/interp/property.go` | Generators, the run loop and shrinking |
| Formatter | `internal/format` | Rewrites code in one style, keeping comments; refuses any change to the tokens |
| Diagnostics | `internal/diag` | Prints errors with the source line and a caret |
| Playground | `cmd/nerve-wasm`, `playground/` | WebAssembly build and the browser page |
| Docs | `docs` | Turns the pages into a website, colours the samples with Nerve's own lexer, and tests them |

## Status

Version 1.0. Everything in this README works and is tested. [CHANGELOG.md](CHANGELOG.md) lists what is in it, and [ROADMAP.md](ROADMAP.md) how it got there. Nerve is a small language for learning and for small programs: it has no package manager, no network service and no debugger.

## Credits

The idea of functions declaring the services they use, and of tests swapping them with `provide`, comes from [Blood](https://github.com/anomalyco/blood). Nerve is a separate, much smaller language with its own Python-style design and implementation.

## License

MIT, see [LICENSE](LICENSE).
