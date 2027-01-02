# Syntax

A short overview of everything you can write in Nerve. The [guide](basics.md) explains it with examples.

## Lines and blocks

A program is a text file in UTF-8, and its name ends in `.nrv`.

One statement goes on one line. A line that ends with `:` starts a block, and everything indented below it belongs to the block. The standard is 4 spaces, and any number works if it is the same for the whole block. A tab counts as 4 spaces.

A block with one short statement can stay on the same line: `if n < 0: return 0`.

Inside `(...)`, `[...]` and `{...}` you can start new lines wherever you like. `#` starts a comment.

Blocks and brackets can be 200 levels deep, and one expression can have 2,000 parts. Code that people write doesn't get near that.

```python lines.nrv
prices = {
    "coffee": 12.5,  # a comment
    "cake": 9.0,
}
for name in prices: print(name)
```

```text nerve run lines.nrv
coffee
cake
```

## Keywords

These words have a meaning of their own, so you can't use them as names.

| Keywords | For | Explained in |
|---|---|---|
| `def`, `return`, `lambda`, `pass` | functions, and a block that does nothing | [The basics](basics.md#functions) |
| `if`, `elif`, `else`, `while`, `for`, `in`, `break`, `continue` | conditions and loops | [The basics](basics.md#conditions) |
| `and`, `or`, `not`, `true`, `false`, `nil` | conditions and values | [The basics](basics.md#conditions) |
| `struct`, `match`, `case` | structs, and choosing by value | [Structs and match](structs.md) |
| `needs`, `provide`, `service`, `layer`, `as` | services | [Services](services.md) |
| `fails`, `fail`, `try` | errors | [Errors](errors.md) |
| `test`, `assert` | tests | [Tests](tests.md) |
| `race`, `parallel`, `do` | several things at once | [Race and parallel](branches.md) |
| `import`, `from` | using other files | [Modules](modules.md) |

## Operators

From what is worked out first to what is worked out last:

| Operators | For |
|---|---|
| `f(x)`, `xs[0]`, `p.x`, `f()?` | calls, items, fields, and passing an error up |
| `-x`, `try f()` | minus, and getting an error as a value |
| `*`, `/`, `%` | times, divided by, and what is left over |
| `+`, `-` | plus and minus, and joining text or lists |
| `??` | another value for an error or `nil` |
| `==`, `!=`, `<`, `<=`, `>`, `>=`, `in`, `not in` | comparing |
| `not` | the opposite |
| `and` | both |
| `or` | at least one |

Operators in the same row are worked out from left to right. `and` and `or` stop as soon as the answer is clear. Use brackets when in doubt.

```python values
1 + 2 * 3  # 7
10 - 3 - 2  # 5
parse_int("x") ?? 1 + 1 == 2  # true
not 1 > 2 and true  # true
```

`1 < x < 5` doesn't work. Write `1 < x and x < 5`.

## Functions

The first line of a function can have all of this, in this order:

```python head.nrv
def load(p: str, tries: int) -> str needs Fs, Clock fails NotFound, IoError:
    for i in range(tries - 1):
        r = try Fs.read_text(p)
        if not is_error(r):
            return r
        Clock.sleep(100)
    return Fs.read_text(p)?
```

- The types of parameters, and `->` with the type of the result, can be left out.
- `needs` lists services and `fails` lists errors. Leave them out if there are none.

## Types

| Type | Values |
|---|---|
| `int` | whole numbers |
| `float` | all numbers. An int is fine where a float is asked for |
| `str` | text |
| `bool` | `true` and `false` |
| `nil` | only `nil` |
| `list` | any list |
| `list[int]`, `list[str]`, ... | a list in which every item has this type |
| `map` | any map |
| `function` | functions |
| `any` | everything |
| `User` | values of `struct User` |

Parameters, results and struct fields can have types. Names can't: Nerve sees what you put in them.

Types are checked twice. Before the program runs, Nerve reports what it is sure is wrong. While it runs, it checks every call, every result and every field.
