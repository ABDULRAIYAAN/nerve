# Install and run

You need Go to install Nerve. After that it is one command with everything in it.

## Install

Get [Go](https://go.dev/dl/) 1.22 or newer, then:

```sh
go install github.com/ABDULRAIYAAN/nerve/cmd/nerve@latest
```

This puts `nerve` in Go's `bin` folder. If your terminal can't find it, add the folder that `go env GOPATH` prints, followed by `/bin`, to your `PATH`.

You can also build it from the source:

```sh
git clone https://github.com/ABDULRAIYAAN/nerve
cd nerve
go build -o nerve ./cmd/nerve
```

Check that it works:

```text nerve version
nerve 1.0.0
```

## Your first program

Save this as `hello.nrv`. Nerve files end in `.nrv`.

```python hello.nrv
def greeting(name: str) -> str:
    return "Hello, {name}!"

print(greeting("Ada"))
```

```text nerve run hello.nrv
Hello, Ada!
```

`{name}` inside the quotes is replaced by the value of `name`. Any expression can go there.

## Your first test

Tests live next to the code they test. Add one to the end of the file:

```python hello.nrv
def greeting(name: str) -> str:
    return "Hello, {name}!"

print(greeting("Ada"))

test "greets by name":
    assert greeting("Grace") == "Hello, Grace!"
```

```text nerve test hello.nrv
hello.nrv
  PASS  greets by name 1µs
1 passed, 0 failed in 158µs
```

`nerve run` skips the tests, and `nerve test` runs them. If an `assert` is false, Nerve shows both sides of it.

## Your first service

Now make the greeting depend on the time. The clock is a service, so Nerve wants to see it in the first line. Leave it out to see what happens:

```python hello.nrv
def greeting(name: str) -> str:
    hour = (Clock.now() / 3600000) % 24
    if hour < 12:
        return "Good morning, {name}!"
    return "Hello, {name}!"

print(greeting("Ada"))
```

```text nerve run hello.nrv
check error: greeting() uses Clock, but its signature doesn't say so. Add `needs Clock` after the parameters
  --> hello.nrv:2:13
   |
 2 |     hour = (Clock.now() / 3600000) % 24
   |             ^
1 problem found in hello.nrv
```

The message says what to add. With `needs Clock` in place, a test can stop the clock at any time it likes:

```python hello.nrv
def greeting(name: str) -> str needs Clock:
    hour = (Clock.now() / 3600000) % 24
    if hour < 12:
        return "Good morning, {name}!"
    return "Hello, {name}!"

test "says good morning at 9":
    provide FixedClock(9 * 3600000):
        assert greeting("Ada") == "Good morning, Ada!"

test "says hello at 3 in the afternoon":
    provide FixedClock(15 * 3600000):
        assert greeting("Ada") == "Hello, Ada!"
```

```text nerve test hello.nrv
hello.nrv
  PASS  says good morning at 9 6µs
  PASS  says hello at 3 in the afternoon 1µs
2 passed, 0 failed in 237µs
```

`Clock.now()` counts milliseconds, and an hour has 3600000 of them.

## Try things out

Run `nerve` without a file to get a prompt. Type code, and see what it gives. A line that ends with `:` starts a block, and an empty line ends it.

```text prompt
>>> xs = [3, 1, 2]
>>> xs.map(lambda x: x * 10)
[30, 10, 20]
>>> def double(n):
...     return n * 2
...
>>> double(21)
42
>>> dubble(21)
check error: 'dubble' is not defined. Did you mean 'double'?
  --> <repl>:1:1
   |
 1 | dubble(21)
   | ^
```

`:reset` forgets everything, and `:quit` leaves.

## Your editor

The folder [editors/vscode](https://github.com/ABDULRAIYAAN/nerve/tree/main/editors/vscode) holds an extension for VS Code that colours `.nrv` files and indents for you. Its README says how to install it.

Next, read [The basics](basics.md).
