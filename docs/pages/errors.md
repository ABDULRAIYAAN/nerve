# Errors

A function that can fail says so with `fails`. Code that calls it must do something about the error.

## fail

```python withdraw.nrv
def withdraw(balance: int, amount: int) -> int fails BadAmount, TooMuch:
    if amount <= 0:
        fail BadAmount("{amount} is not an amount")
    if amount > balance:
        fail TooMuch("can't take {amount} from {balance}")
    return balance - amount

print(withdraw(100, 30) ?? 0)
print(withdraw(100, 300) ?? 0)
```

```text nerve run withdraw.nrv
70
0
```

`fail` leaves the function with an error. An error has a name, like `TooMuch`, and can have a message. You don't have to declare the name anywhere else. It only has to be in the function's `fails` list.

## Three ways to handle one

| Write | When |
|---|---|
| `f() ?? other` | you have another value to use |
| `f()?` | the function that called you should handle it |
| `try f()` | you want to look at the error |

If you write none of them, the check stops you:

```python forgot.nrv
size = parse_int("12")
print(size + 1)
```

```text nerve run forgot.nrv
check error: parse_int() can fail with Malformed. Handle it: add ? to pass the error up, ?? to use a fallback, or try to look at the error
  --> forgot.nrv:1:8
   |
 1 | size = parse_int("12")
   |        ^
1 problem found in forgot.nrv
```

### Use another value

`??` gives the value on its right if the one on its left is an error or `nil`:

```python values
parse_int("12") ?? 0  # 12
parse_int("twelve") ?? 0  # 0
{"a": 1}.get("b") ?? 5  # 5
parse_int("twelve") ?? parse_int("12") ?? 0  # 12
```

To ignore an error, write `?? nil`. It is short, and it shows that you meant to.

`??` is worked out after `+` and before `==`. So `f() ?? 0 == 5` means what you would think, but inside a sum it needs brackets: `1 + (f() ?? 0)`.

### Pass it up

`?` gives the value if there is one. If there is an error, it leaves the function with that error. The function must then list it:

```python config.nrv
def load_size(path: str) -> int needs Fs fails NotFound, IoError, Malformed:
    text = Fs.read_text(path)?
    return parse_int(text)?

match try load_size("size.txt"):
    case NotFound:
        print("there is no size.txt")
    case Malformed:
        print("size.txt doesn't hold a number")
    case IoError:
        print("size.txt can't be read")
    case size:
        print("the size is", size)
```

```text nerve run config.nrv
there is no size.txt
```

`return f()` passes an error up as well, so `return parse_int(text)` would do the same as the last line of `load_size`.

Leave one out of the list, and Nerve says which:

```python missing.nrv
def load_size(path: str) -> int needs Fs fails NotFound:
    text = Fs.read_text(path)?
    return parse_int(text) ?? 0
```

```text nerve check missing.nrv
check error: the ? passes IoError up, so load_size() must list it. Add `fails IoError` after the parameters (or use ?? to handle it here)
  --> missing.nrv:2:15
   |
 2 |     text = Fs.read_text(path)?
   |               ^
1 problem found in missing.nrv
```

### Look at it

`try` gives you the result or the error, as a value. `is_error` tells them apart, and an error has a `name` and a `message`:

```python values
r = try parse_int("twelve")
is_error(r)  # true
r.name  # "Malformed"
r.message  # "\"twelve\" is not a whole number"
is_error(try parse_int("12"))  # false
```

To do something different for each error, use [match](structs.md#match-on-errors).

An error you keep in a name is still an error. Using it as if it were the result, like `r + 1`, stops the program.

## At the top and in tests

Code outside a function can use `?` too. There is nobody to pass the error to, so it stops the program:

```python top.nrv
print("starting")
size = parse_int("twelve")?
print("never printed")
```

```text nerve run top.nrv
starting
unhandled error: Malformed: "twelve" is not a whole number (nothing caught it with ?? before it reached the top)
  --> top.nrv:2:8
   |
 2 | size = parse_int("twelve")?
   |        ^
```

In a test, `?` is the easy way to say "this should work". If it doesn't, the test fails and shows the error.

```python withdraw_test.nrv
def half(n: int) -> int fails Odd:
    if n % 2 == 1:
        fail Odd("{n} can't be split")
    return n / 2

test "half of an even number":
    assert half(10)? == 5

test "an odd number is an error":
    r = try half(7)
    assert r.name == "Odd"
```

```text nerve test withdraw_test.nrv
withdraw_test.nrv
  PASS  half of an even number 3µs
  PASS  an odd number is an error 1µs
2 passed, 0 failed in 203µs
```

## Built-in errors

| Error | Comes from |
|---|---|
| `NotFound` | `Fs.read_text`, `Fs.delete` and `Fs.list`, when there is no such file or folder |
| `IoError` | `Fs`, when the disk says no: no permission, a folder instead of a file, a full disk |
| `Malformed` | `parse_int` and `parse_float`, when the text is not a number |
| `Empty` | `Random.choice`, for a list with nothing in it |

## Mistakes are not errors

A position that isn't in a list, a division by zero or a wrong type is a mistake in the program. It stops the program with a message that points at the line. `??` and `try` don't catch it.

```python mistake.nrv
xs = [1, 2, 3]
print(xs[3] ?? 0)
```

```text nerve run mistake.nrv
runtime error: index 3 is out of range for a list of length 3
  --> mistake.nrv:2:9
   |
 2 | print(xs[3] ?? 0)
   |         ^
```

Use `fails` for what can go wrong in a correct program, like a missing file. Fix the code for the rest.
