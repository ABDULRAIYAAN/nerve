# Command line

Everything is in one command, `nerve`. Without arguments it starts a prompt.

| Command | Does |
|---|---|
| [nerve run](#nerve-run) | checks a program and runs it |
| [nerve test](#nerve-test) | runs tests |
| [nerve check](#nerve-check) | looks for mistakes without running anything |
| [nerve fmt](#nerve-fmt) | puts files in the standard style |
| [nerve bytecode](#nerve-bytecode) | shows what a program is compiled to |
| [nerve repl](#nerve-repl) | starts the prompt, like `nerve` alone |
| [nerve version](#nerve-version) | prints the version |

The samples on this page use these two files:

```python add.nrv
def add(a, b):
    return a + b

print(add(1, 2))

test "adds":
    assert add(2, 3) == 5

test "adds zero" for n in ints(-100, 100):
    assert add(n, 0) == n
```

```python messy.nrv
def half( n ):
  return n/2   # drops the rest

print(half(7))
```

```text nerve run messy.nrv
3
```

## nerve run

`nerve run file.nrv` checks the file and everything it imports. If there are no mistakes, it runs the program with the real files, clock, randomness and environment. `nerve file.nrv` is short for the same.

```text nerve run add.nrv
3
```

`--engine tree` runs the program without compiling it first. It is slower and gives the same results. It is there to check the compiler, and `--engine vm` is the normal way.

## nerve test

`nerve test` runs the [tests](tests.md) in all `.nrv` files in the current folder and the folders in it. Give it files or folders to run only those.

The code around the tests runs first, with the real services, so that the tests can use what it defines. Only the tests themselves start without any.

```text nerve test add.nrv
add.nrv
  PASS  adds 1µs
  PASS  adds zero 100 inputs, 36µs
2 passed, 0 failed in 258µs
```

| Option | Does |
|---|---|
| `-k name` | runs only the tests with `name` in their name. If there are none, that is an error |
| `--seed 7` | uses the same made-up inputs, and the same orders of branches, in every run |
| `--cases 500` | tries 500 inputs or orders for each test, not 100 |
| `--engine tree` | runs without compiling, as in `nerve run` |

```text nerve test add.nrv -k zero --cases 500
add.nrv
  PASS  adds zero 500 inputs, 126µs
1 passed, 0 failed in 373µs
```

## nerve check

`nerve check` looks for mistakes in the files and folders you give it, or in the current folder, and runs nothing. It finds:

- services that are used but not listed in `needs`, or not provided
- errors that nobody handles, or that are missing in `fails`
- names that don't exist, with a guess at what you meant
- values of the wrong type
- branches of a `parallel` that get in each other's way

```text nerve check add.nrv
ok 1 file, no problems
```

`run` and `test` do the same check first. Nerve only reports what it is sure about, so a correct program always passes.

## nerve fmt

`nerve fmt` rewrites files and folders in one standard style: 4 spaces for a block, spaces around operators, no more than two empty lines. Comments stay, and the meaning never changes.

`--check` lists the files that aren't in the standard style, and leaves them as they are:

```text nerve fmt --check .
messy.nrv
```

```text nerve fmt messy.nrv
formatted messy.nrv
```

The file now looks like this:

```python messy.nrv
def half(n):
    return n / 2  # drops the rest

print(half(7))
```

## nerve bytecode

`nerve bytecode file.nrv` shows the instructions that the program is compiled to: the line in the file, the number of the instruction, and what it does.

```text nerve bytecode messy.nrv
top level
   1     0  closure        half
         1  set global     half
   4     2  global         print
         3  global         half
         4  const          7
         5  call           1
         6  call           1
         7  discard
         8  end

half(n)
   2     0  local          n
         1  const          2
         2  div
         3  return
   1     4  end
```

You never need this to write a program. It is there if you want to see how a language works inside.

## nerve repl

Starts the prompt, where you can try things out. `nerve` alone does the same. [Try things out](start.md#try-things-out) shows a session.

## nerve version

```text nerve version
nerve 1.0.0
```

`nerve help` prints a short list of all commands.

## Exit codes

Scripts can look at the exit code of `nerve`:

| Code | Means |
|---|---|
| 0 | all went well |
| 1 | there was a mistake in the program, a failed test, or a file that `nerve fmt --check` would change |
| 2 | the command itself was wrong, for example a file or an option that doesn't exist |
