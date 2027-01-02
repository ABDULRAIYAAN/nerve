# Built-in functions

These functions are always there. You don't import them, and none of them needs a service.

## Showing values

### print

`print(a, b, ...)` writes its arguments on one line, with a space between them. Without arguments it writes an empty line.

```python print.nrv
print("total:", 3 * 4)
print("a", 1, 2.0, true, nil, ["x"])
```

```text nerve run print.nrv
total: 12
a 1 2.0 true nil ["x"]
```

Printing is the one thing a function may do without listing it.

### str

`str(value)` gives the text that `print` would show. `"{value}"` does the same.

```python values
str(42)  # "42"
str([1, "a"])  # "[1, \"a\"]"
```

### repr

`repr(value)` is like `str`, but puts text in quotes, the way you would write it in code. Good for finding out what a value really is.

```python values
repr("42")  # "\"42\""
repr(42)  # "42"
```

### type

`type(value)` gives the name of the value's type as text.

```python values
type(1)  # "int"
type(1.5)  # "float"
type("hi")  # "str"
type([])  # "list"
type({})  # "map"
type(nil)  # "nil"
type(print)  # "function"
type(try parse_int("x"))  # "error"
```

For a struct it is the struct's name.

## Numbers

### int

`int(value)` turns a number into an int. A float loses what comes after the point, and `true` and `false` become 1 and 0. Text is a mistake: use [parse_int](#parse_int).

```python values
int(2.9)  # 2
int(-2.9)  # -2
int(true)  # 1
```

### float

`float(value)` turns an int into a float. Text is a mistake: use [parse_float](#parse_float).

```python values
float(3)  # 3.0
float(1) / 3  # 0.3333333333333333
```

### parse_int

`parse_int(text)` reads a whole number. Spaces around it are fine. Fails with `Malformed` if the text is anything else.

```python values
parse_int("42") ?? 0  # 42
parse_int(" -7\n") ?? 0  # -7
parse_int("4.2") ?? 0  # 0
```

### parse_float

`parse_float(text)` reads a number with or without a point. Fails with `Malformed` if the text is anything else.

```python values
parse_float("2.5") ?? 0.0  # 2.5
parse_float("3") ?? 0.0  # 3.0
parse_float("two") ?? 0.0  # 0.0
```

### abs

`abs(number)` is the number without its minus sign.

```python values
abs(-4)  # 4
abs(2.5)  # 2.5
```

### min

`min(a, b, ...)` gives the smallest of its arguments, and `min(list)` the smallest item of a list. An empty list is a mistake.

```python values
min(3, 1, 2)  # 1
min(["pear", "apple"])  # "apple"
```

### max

`max(a, b, ...)` gives the largest of its arguments, and `max(list)` the largest item of a list. An empty list is a mistake.

```python values
max(3, 1, 2)  # 3
max([0.5, 2])  # 2
```

## Lists

### len

`len(value)` counts the letters of a text, the items of a list or the keys of a map.

```python values
len("hello")  # 5
len([1, 2])  # 2
len({"a": 1})  # 1
```

### range

`range(stop)` gives the ints from 0 up to `stop`, without `stop` itself. `range(start, stop)` starts somewhere else, and `range(start, stop, step)` takes bigger steps or goes down.

```python values
range(4)  # [0, 1, 2, 3]
range(2, 5)  # [2, 3, 4]
range(10, 0, -3)  # [10, 7, 4, 1]
range(0)  # []
```

### sum

`sum(list)` adds up the numbers in a list. The sum of an empty list is 0.

```python values
sum([1, 2, 3])  # 6
sum([1, 0.5])  # 1.5
sum([])  # 0
```

### sorted

`sorted(list)` gives a new list in order, smallest first. To sort the list itself, use its [sort](methods.md#sort) method.

```python values
sorted([3, 1, 2])  # [1, 2, 3]
sorted(["b", "a"])  # ["a", "b"]
sorted([[2, "x"], [1, "y"]])  # [[1, "y"], [2, "x"]]
```

Items must be all numbers, all text, all bools or all lists. Lists are compared item by item, which is a way to sort by a key.

## Errors

### is_error

`is_error(value)` is `true` if the value is an error. It is made for `try`, and for calls that can fail. See [Errors](errors.md#look-at-it).

```python values
is_error(parse_int("x"))  # true
is_error(parse_int("1"))  # false
```

## Generators

These make the inputs of a [property test](tests.md#property-tests). Outside of `test "..." for` they have no use.

### ints

`ints(lo, hi)` makes whole numbers from `lo` to `hi`, both included.

### floats

`floats(lo, hi)` makes numbers from `lo` to `hi`.

### bools

`bools()` makes `true` or `false`.

### strs

`strs(max)` makes text of up to `max` letters, at most 10000.

### lists

`lists(gen, max)` makes lists of up to `max` items that come from another generator. They can be nested: `lists(lists(bools(), 3), 3)`.

### one_of

`one_of(list)` picks one of the items of a list.

```python gens.nrv
test "numbers" for n in ints(1, 6), f in floats(0, 1):
    assert n >= 1 and n <= 6
    assert f >= 0 and f <= 1

test "bools and text" for b in bools(), s in strs(8):
    assert b == true or b == false
    assert len(s) <= 8

test "lists" for xs in lists(ints(0, 9), 5):
    assert len(xs) <= 5

test "choices" for day in one_of(["sat", "sun"]):
    assert day.starts_with("s")
```

```text nerve test gens.nrv
gens.nrv
  PASS  numbers 100 inputs, 37µs
  PASS  bools and text 100 inputs, 32µs
  PASS  lists 100 inputs, 33µs
  PASS  choices 100 inputs, 64µs
4 passed, 0 failed in 371µs
```
