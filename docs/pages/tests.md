# Tests

Tests are part of the language. Write `test`, a name and a block, in the same file as the code.

## test and assert

```python pages.nrv
def page_count(rows: int) -> int:
    return rows / 25

test "no rows need no pages":
    assert page_count(0) == 0

test "a full page":
    assert page_count(25) == 1

test "all rows fit on the pages":
    assert page_count(30) * 25 >= 30
```

```text nerve test pages.nrv
pages.nrv
  PASS  no rows need no pages 2µs
  PASS  a full page 0µs
  FAIL  all rows fit on the pages
        assertion failed: 25 >= 30 is false
          --> pages.nrv:11:5
            |
         11 |     assert page_count(30) * 25 >= 30
            |     ^
2 passed, 1 failed in 208µs
```

`assert` takes a condition. If it is false, the test fails. For a comparison, Nerve shows the values on both sides. You can add a message after a comma: `assert ok, "the cart is empty"`.

`nerve test` without a file runs the tests in every `.nrv` file below the current folder. `-k` picks tests by a part of their name:

```text nerve test pages.nrv -k "full page"
pages.nrv
  PASS  a full page 2µs
1 passed, 0 failed in 211µs
```

## Every test starts clean

- A test has no services. It must [provide](services.md#tests-start-with-nothing) the ones it uses.
- The lists, maps and structs at the top of the file are put back before every test. What one test changes, the next one doesn't see.
- The file's own code outside tests runs once, before the first test. What it prints is not shown.

```python cart.nrv
cart = ["pen"]

test "adds to the cart":
    cart.push("pad")
    assert len(cart) == 2

test "starts with one thing":
    assert len(cart) == 1
```

```text nerve test cart.nrv
cart.nrv
  PASS  adds to the cart 2µs
  PASS  starts with one thing 0µs
2 passed, 0 failed in 152µs
```

## Property tests

You will not think of every input. Say what should always be true, and let Nerve look for an input that breaks it:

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
0 passed, 1 failed in 290µs
```

The test runs with 100 inputs. When one fails, Nerve makes it smaller, step by step, for as long as the test still fails. You see the smallest input that it found. Here that is one row, and the bug is easy to see: a page that isn't full gets lost.

```python pages.nrv
def page_count(rows: int) -> int:
    return (rows + 24) / 25

test "all rows fit on the pages" for rows in ints(0, 1000):
    assert page_count(rows) * 25 >= rows
```

```text nerve test pages.nrv
pages.nrv
  PASS  all rows fit on the pages 100 inputs, 33µs
1 passed, 0 failed in 199µs
```

Use more than one input with a comma:

```python sort.nrv
def insert_sorted(xs: list, x: int) -> list:
    out = xs.filter(lambda y: y <= x)
    out.push(x)
    return out + xs.filter(lambda y: y > x)

test "stays sorted" for xs in lists(ints(-9, 9), 20), x in ints(-9, 9):
    out = insert_sorted(sorted(xs), x)
    assert out == sorted(out)
    assert len(out) == len(xs) + 1
```

```text nerve test sort.nrv
sort.nrv
  PASS  stays sorted 100 inputs, 393µs
1 passed, 0 failed in 610µs
```

Good things to ask for: doing it twice gives the same result, doing and undoing gives back what you had, nothing gets lost, and the fast way agrees with the simple way.

## Generators

What comes after `in` is a generator. It makes the inputs.

| Generator | Makes | Gets smaller by going to |
|---|---|---|
| `ints(lo, hi)` | whole numbers from `lo` to `hi` | 0, or the end nearest to it |
| `floats(lo, hi)` | numbers from `lo` to `hi` | 0, and numbers without decimals |
| `bools()` | `true` or `false` | `false` |
| `strs(max)` | text of up to `max` letters, digits, spaces and `_-.,!?` | shorter text, and the letter `a` |
| `lists(gen, max)` | lists of up to `max` items made by `gen` | fewer and smaller items |
| `one_of(list)` | one of the items of `list` | items nearer to the start |

About one in eight inputs is an extreme one on purpose, such as the smallest number, the largest one, zero or an empty list. That is where many bugs are.

## Repeat a run

The inputs come from a seed, which is different for each run. When a test fails, Nerve prints the command that repeats it:

- `--seed 7` uses the same inputs again.
- `--cases 500` tries 500 inputs, not 100.

Tests with `race` or `parallel` run many times as well, in different orders. See [Race and parallel](branches.md#tests-try-many-orders).
