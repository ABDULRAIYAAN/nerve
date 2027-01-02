# Error messages

Every message says what is wrong, points at the place, and says how to fix it when Nerve can tell. This page explains the common ones.

The first word tells you when it was found:

| Message starts with | Found |
|---|---|
| `syntax error` | while reading the file |
| `import error` | while looking for the files it imports |
| `check error` and `type error` | before the program runs |
| `runtime error` and `unhandled error` | while it runs |
| `assertion failed` | by an `assert` |

Below the message is the file, the line and the column, and then the line itself with a `^` below the place.

## Services

### A service that isn't listed

```python a1.nrv
def save(text: str):
    Fs.write_text("out.txt", text) ?? nil
```

```text nerve check a1.nrv
check error: save() uses Fs, but its signature doesn't say so. Add `needs Fs` after the parameters
  --> a1.nrv:2:5
   |
 2 |     Fs.write_text("out.txt", text) ?? nil
   |     ^
1 problem found in a1.nrv
```

Add `needs Fs` to the first line of the function. Every function that calls `save` needs it too.

### A test without a layer

```python a2.nrv
test "saves":
    Fs.write_text("out.txt", "hi") ?? nil
    assert Fs.exists("out.txt")
```

```text nerve check a2.nrv
check error: this test uses Fs, but no layer for it is provided. Wrap the code in `provide MemFs:` (layers for Fs: RealFs, MemFs)
  --> a2.nrv:2:5
   |
 2 |     Fs.write_text("out.txt", "hi") ?? nil
   |     ^
check error: this test uses Fs, but no layer for it is provided. Wrap the code in `provide MemFs:` (layers for Fs: RealFs, MemFs)
  --> a2.nrv:3:12
   |
 3 |     assert Fs.exists("out.txt")
   |            ^
2 problems found in a2.nrv
```

Put the code of the test in a `provide` block. See [Tests start with nothing](services.md#tests-start-with-nothing).

## Errors

### An error nobody handles

```python b1.nrv
text = Fs.read_text("notes.txt")
```

```text nerve check b1.nrv
check error: Fs.read_text() can fail with NotFound, IoError. Handle it: add ? to pass the error up, ?? to use a fallback, or try to look at the error
  --> b1.nrv:1:11
   |
 1 | text = Fs.read_text("notes.txt")
   |           ^
1 problem found in b1.nrv
```

Choose [one of the three ways](errors.md#three-ways-to-handle-one) to handle it.

### An error that isn't listed

```python b2.nrv
def load() -> str needs Fs:
    return Fs.read_text("notes.txt")?
```

```text nerve check b2.nrv
check error: the ? passes NotFound, IoError up, so load() must list them. Add `fails NotFound, IoError` after the parameters (or use ?? to handle it here)
  --> b2.nrv:2:15
   |
 2 |     return Fs.read_text("notes.txt")?
   |               ^
1 problem found in b2.nrv
```

Add the errors to `fails`, or handle them in this function.

### An error that reached the top

```python b3.nrv
n = parse_int("many")?
```

```text nerve run b3.nrv
unhandled error: Malformed: "many" is not a whole number (nothing caught it with ?? before it reached the top)
  --> b3.nrv:1:5
   |
 1 | n = parse_int("many")?
   |     ^
```

`?` passed the error up, and there was nobody left to handle it.

## Names and types

### A name that doesn't exist

```python c1.nrv
total = 5
print(totl)
```

```text nerve check c1.nrv
check error: 'totl' is not defined. Did you mean 'total'?
  --> c1.nrv:2:7
   |
 2 | print(totl)
   |       ^
1 problem found in c1.nrv
```

### The wrong type

```python c2.nrv
def double(n: int) -> int:
    return n * 2

print(double("4"))
print("total: " + double(4))
```

```text nerve check c2.nrv
type error: double() expects n to be int, but this is str
  --> c2.nrv:4:14
   |
 4 | print(double("4"))
   |              ^
type error: can't use '+' on str and int. To join text and a value, use "{value}" inside the string, or str(value)
  --> c2.nrv:5:17
   |
 5 | print("total: " + double(4))
   |                 ^
2 problems found in c2.nrv
```

### A condition that isn't true or false

```python c3.nrv
names = ["ada"]
if len(names):
    print("someone is here")
```

```text nerve check c3.nrv
type error: the if condition must be true or false, but this is int
  --> c3.nrv:2:4
   |
 2 | if len(names):
   |    ^
1 problem found in c3.nrv
```

Write the comparison you mean: `if len(names) > 0:`.

## Reading the file

### A block is missing

```python d1.nrv
if true:
print("hi")
```

```text nerve check d1.nrv
syntax error: expected an indented block after the if condition
  --> d1.nrv:2:1
   |
 2 | print("hi")
   | ^
```

What belongs to the block must be indented.

### A colon is missing

```python d2.nrv
if 1 < 2
    print("hi")
```

```text nerve check d2.nrv
syntax error: expected ':' after the if condition, found end of line
  --> d2.nrv:1:9
   |
 1 | if 1 < 2
   |         ^
```

### The indentation doesn't fit

```python d3.nrv
if true:
        print("one")
    print("two")
```

```text nerve check d3.nrv
syntax error: this line's indentation doesn't match any outer block
  --> d3.nrv:3:5
   |
 3 |     print("two")
   |     ^
```

Lines of the same block start at the same column. An editor that shows spaces helps, and so does not mixing tabs and spaces.

### Single quotes

```python d4.nrv
print('hi')
```

```text nerve check d4.nrv
syntax error: text goes in double quotes, like "hi"
  --> d4.nrv:1:7
   |
 1 | print('hi')
   |       ^
```

## While it runs

These are mistakes in the program, so `??` and `try` don't catch them.

### A position that isn't there

```python e1.nrv
xs = [10, 20]
i = len(xs)
print(xs[i])
```

```text nerve run e1.nrv
runtime error: index 2 is out of range for a list of length 2
  --> e1.nrv:3:9
   |
 3 | print(xs[i])
   |         ^
```

The last item is at position 1, because counting starts at 0. `xs[-1]` is always the last one.

### A key that isn't there

```python e2.nrv
ages = {"ada": 36}
print(ages["tim"])
```

```text nerve run e2.nrv
runtime error: key "tim" is not in the map (use m.get(key) to get nil instead)
  --> e2.nrv:2:11
   |
 2 | print(ages["tim"])
   |           ^
```

### Too deep

```python e3.nrv
def count_down(n):
    return count_down(n - 1)

count_down(3)
```

```text nerve run e3.nrv
runtime error: too much recursion (more than 10000 calls deep) in count_down()
  --> e3.nrv:2:12
   |
 2 |     return count_down(n - 1)
   |            ^
```

The function calls itself and never stops. It needs a case in which it doesn't.

### A number that is too big

```python e4.nrv
n = 1
for i in range(70):
    n = n * 2
```

```text nerve run e4.nrv
runtime error: integer overflow in 4611686018427387904 * 2
  --> e4.nrv:3:11
   |
 3 |     n = n * 2
   |           ^
```

Use a float if the number doesn't have to be exact.
