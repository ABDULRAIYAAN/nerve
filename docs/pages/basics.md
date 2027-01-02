# The basics

If you know some Python, most of this page will look familiar. The list at the end says what is different.

## Values

```python values
42  # 42
2.5  # 2.5
"text"  # "text"
true  # true
nil  # nil
[1, 2, 3]  # [1, 2, 3]
{"ada": 36, "grace": 45}  # {"ada": 36, "grace": 45}
```

`nil` means "no value". Write long numbers with `_` between the digits if you like: `1_000_000`.

In samples like this one, the part after `#` is the value of the line.

## Names

`=` gives a value a name. The name can get a different value later.

```python values
price = 20
price += 5
price  # 25
```

`+=`, `-=`, `*=` and `/=` change a name's value. Names are made of the letters a to z, small or capital, digits and `_`, and don't start with a digit. A `#` starts a comment.

## Numbers

Whole numbers are `int`, and numbers with a point are `float`.

```python values
7 / 2  # 3
7.0 / 2  # 3.5
7 % 2  # 1
2 + 3 * 4  # 14
(2 + 3) * 4  # 20
-7 / 2  # -3
-7 % 3  # -1
1 == 1.0  # true
```

Dividing two ints gives an int and drops what is left over. If either number is a float, the result is a float.

An int can hold numbers up to about 9 quintillion (19 digits). Going over that stops the program with a message, and so does dividing by zero. You never get a wrong number without noticing.

## Text

Text goes in double quotes, and `{...}` puts a value into it.

```python values
name = "Ada"
"Hello, {name}!"  # "Hello, Ada!"
"1 + 1 is {1 + 1}"  # "1 + 1 is 2"
"ab" + "cd"  # "abcd"
"ab" * 3  # "ababab"
"ell" in "hello"  # true
name[0]  # "A"
name[-1]  # "a"
len("héllo")  # 5
"say \"hi\" \{not a value}"  # "say \"hi\" {not a value}"
```

`\n` is a new line, `\t` a tab, `\"` a quote, `\\` a backslash and `\{` a plain `{`. Quotes can't be used inside `{...}`, so for something like `scores["ada"]`, give it a name first.

Text can't be changed. Methods like `upper` and `replace` give you new text. See [all text methods](methods.md#text).

## Lists

```python values
xs = [3, 1, 2]
xs.push(4)
xs[0]  # 3
xs[-1]  # 4
xs[0] = 9
xs  # [9, 1, 2, 4]
xs.slice(1, 3)  # [1, 2]
2 in xs  # true
[1, 2] + [3]  # [1, 2, 3]
```

A list grows with `push` and shrinks with `pop`. Negative positions count from the end. A position that isn't there stops the program.

A list is shared, not copied. If two names hold the same list, both see a change:

```python values
a = [1, 2]
b = a
c = a.copy()
a.push(3)
b  # [1, 2, 3]
c  # [1, 2]
```

See [all list methods](methods.md#lists).

## Maps

A map connects keys to values, and remembers the order in which keys were added. Keys can be an int, float, str, bool or `nil`.

```python values
ages = {"ada": 36}
ages["grace"] = 45
ages["ada"]  # 36
"tim" in ages  # false
ages.get("tim")  # nil
ages.get("tim", 0)  # 0
ages.keys()  # ["ada", "grace"]
```

Reading a missing key with `[...]` stops the program. Use `get` when a key may be missing. See [all map methods](methods.md#maps).

## Conditions

```python sizes.nrv
def size(n: int) -> str:
    if n < 10:
        return "small"
    elif n < 100:
        return "medium"
    else:
        return "large"

print(size(3), size(50), size(1000))
```

```text nerve run sizes.nrv
small medium large
```

Compare with `==`, `!=`, `<`, `<=`, `>` and `>=`. Combine with `and`, `or` and `not`. Look inside something with `in` and `not in`.

A condition must be `true` or `false`. `if xs:` is an error, so say what you mean: `if len(xs) > 0:`.

Lists, maps and structs are equal when what is in them is equal.

## Loops

```python loops.nrv
for name in ["ada", "grace"]:
    print(name)

for i in range(3):
    print(i)

stock = {"pens": 2, "pads": 7}
for item in stock:
    print(item, stock[item])

n = 100
while n > 10:
    n = n / 2
print(n)
```

```text nerve run loops.nrv
ada
grace
0
1
2
pens 2
pads 7
6
```

`for` goes through the items of a list, the keys of a map or the letters of a text. `break` leaves the loop, and `continue` goes on with the next turn.

`for` works on a copy, so changing a list while looping over it is safe.

## Functions

```python functions.nrv
def area(width: float, height: float) -> float:
    return width * height

def greet(name):
    print("Hi {name}")

greet("Ada")
print(area(3, 2.5))
print(area(height=2, width=4))
```

```text nerve run functions.nrv
Hi Ada
7.5
8
```

You can write the types of the parameters and of the result, or leave them out. Types you write are checked before the program runs, as far as Nerve can see them, and again when the function is called. See [Types](syntax.md#types) for the ones there are.

Arguments can be given by name, in any order. Every parameter needs a value. A function without `return` gives `nil`.

## Short functions

`lambda` makes a function out of one expression. It is handy with `map` and `filter`:

```python values
double = lambda x: x * 2
double(4)  # 8
[1, 2, 3].map(double)  # [2, 4, 6]
[1, 2, 3, 4].filter(lambda x: x % 2 == 0)  # [2, 4]
```

Functions are values. You can keep them in a list, pass them on and return them.

## Names inside functions

A function can read the names around it, but `=` inside a function always makes a name of its own.

```python scope.nrv
count = 0

def add_one():
    count = count + 1
    return count

print(add_one(), add_one(), count)
```

```text nerve run scope.nrv
1 1 0
```

The outer `count` stays 0. To keep something between calls, return the new value, or change what is in a list, map or struct. An `if` or a loop doesn't make new names of its own: a name set inside it is still there after it.

## Coming from Python

| Python | Nerve |
|---|---|
| `None`, `True`, `False` | `nil`, `true`, `false` |
| `'text'` | `"text"`, always double quotes |
| `f"hi {name}"` | `"hi {name}"` |
| `7 / 2` gives 3.5 | `7 / 2` gives 3, and `7.0 / 2` gives 3.5 |
| `-7 % 3` gives 2 | `-7 % 3` gives -1 |
| `if xs:` | `if len(xs) > 0:` |
| `xs.append(x)` | `xs.push(x)` |
| `xs[1:3]` | `xs.slice(1, 3)` |
| `[f(x) for x in xs]` | `xs.map(f)` |
| `a if ok else b` | an `if` block |
| `for k, v in d.items():` | `for k in d:` and then `d[k]` |
| `def f(x=1):` | no default values for parameters, only for [struct fields](structs.md) |
| `class` | [`struct`](structs.md) for data, functions for the rest |
| `raise` and `except` | [`fail`, `?`, `??` and `try`](errors.md) |
| `open(path).read()` | `Fs.read_text(path)`, and [`needs Fs`](services.md) |
