# Structs and match

A struct keeps values that belong together. `match` picks what to do by looking at a value.

## Structs

```python users.nrv
struct User:
    name: str
    age: int = 0
    tags: list = []

ada = User("Ada", 36)
tim = User(name="Tim")
tim.age += 1
tim.tags.push("new")

print(ada)
print(tim.name, tim.age, tim.tags)
```

```text nerve run users.nrv
User(name="Ada", age=36, tags=[])
Tim 1 ["new"]
```

Each field has a name and a type, and can have a default. Fields without a default come first. Make a value by calling the struct's name, with the fields in order or by name.

A default is worked out again for every new value, so two users never share one `tags` list.

Nerve checks the type of a field when a value is made and every time the field changes:

```python wrong.nrv
struct User:
    name: str
    age: int = 0

ada = User("Ada", "36")
```

```text nerve run wrong.nrv
type error: User's field 'age' is int, but this is str
  --> wrong.nrv:5:19
   |
 5 | ada = User("Ada", "36")
   |                   ^
1 problem found in wrong.nrv
```

Two structs are equal when they are of the same kind and all their fields are equal. Like lists, they are shared and not copied. Structs have no methods, so write a function that takes one.

## Match

`match` tries its cases from top to bottom and runs the first one that fits.

```python describe.nrv
struct Point:
    x: float
    y: float

def describe(value) -> str:
    match value:
        case 0:
            return "zero"
        case 1 | 2 | 3:
            return "a small number"
        case "hi" | "hello":
            return "a greeting"
        case Point(x=0, y=0):
            return "the middle"
        case Point(x, y) if x == y:
            return "on the diagonal, at {x}"
        case Point:
            return "some other point"
        case _:
            return "something else"

for v in [0, 2, "hi", Point(0, 0), Point(4, 4), Point(1, 2), 99]:
    print(describe(v))
```

```text nerve run describe.nrv
zero
a small number
a greeting
the middle
on the diagonal, at 4
some other point
something else
```

| Pattern | Fits |
|---|---|
| `0`, `-1.5`, `"hi"`, `true`, `nil` | that value |
| `1 \| 2 \| 3` | any of these |
| `n` | anything, and calls it `n` |
| `_` | anything |
| `Point` | any `Point` |
| `Point(x=0)` | a `Point` whose `x` fits the pattern `0` |
| `Point(a, b)` | a `Point`, and calls its first two fields `a` and `b` |
| `NotFound` | an [error](errors.md) with this name |

Add `if` after a pattern to ask for more, as in `case n if n > 100:`. Patterns can be nested: `User(name=n, home=Point(x=0))`.

A name that starts with a small letter catches the value. A name that starts with a capital stands for a struct or an error.

If no case fits, `match` does nothing, and the program goes on below it. End with `case _:` when you want to be sure.

## Match on errors

`try` gives you either the result or the error, and `match` tells them apart:

```python find.nrv
def find(ages: map, name: str) -> int fails NotFound, Ambiguous:
    hits = ages.keys().filter(lambda n: n.starts_with(name))
    if len(hits) == 0:
        fail NotFound("nobody is called {name}")
    if len(hits) > 1:
        fail Ambiguous("{name} could be {hits}")
    return ages[hits[0]]

ages = {"ada": 36, "adam": 20, "grace": 45}
for name in ["gr", "ad", "tim"]:
    match try find(ages, name):
        case NotFound:
            print(name, "isn't here")
        case Ambiguous:
            print(name, "is more than one person")
        case age:
            print(name, "is", age)
```

```text nerve run find.nrv
gr is 45
ad is more than one person
tim isn't here
```

A plain name like `age` never catches an error. So if you forget a case for an error, it isn't mistaken for a result.
