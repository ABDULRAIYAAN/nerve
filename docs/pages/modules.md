# Modules

Every `.nrv` file is a module. Another file in the same folder can import it.

## import

Say you have this file, `pricing.nrv`:

```python pricing.nrv
struct Item:
    name: str
    price: float
    count: int = 1

TAX = 0.06

def subtotal(items: list) -> float:
    return sum(items.map(lambda it: it.price * it.count))

def with_tax(amount: float) -> float:
    return amount * (1 + TAX)

def parse_count(text: str) -> int fails BadCount:
    n = parse_int(text) ?? 0
    if n < 1:
        fail BadCount("{text} is not a count")
    return n

test "counts more than one":
    assert subtotal([Item("pen", 2.0, 3), Item("pad", 5.0)]) == 11.0
```

Then `shop.nrv` can use it in two ways:

```python shop.nrv
import pricing
from pricing import Item, with_tax

cart = [Item("coffee", 12.5, 2), Item("cake", 9.0)]
total = with_tax(pricing.subtotal(cart))
print("total: {total}")
```

```text nerve run shop.nrv
total: 36.04
```

- `import pricing` gives you the module. Write `pricing.` before the names in it.
- `from pricing import Item, with_tax` gives you the names themselves.

Imports go at the top level of a file. Import structs with `from` if you want to use them in `match`, and services and layers if you want to use them in `needs` and `provide`.

## What runs when

A module runs once, the first time it is imported, and its functions see the names of their own file. `nerve test shop.nrv` only runs the tests in `shop.nrv`. To run those of every file, give it the folder, or nothing:

```text nerve test -k count
pricing.nrv
  PASS  counts more than one 5µs
1 passed, 0 failed in 358µs
```

Two files can't import each other. Nerve shows the loop, and the way out is to move what both of them need into a third file.

## Checks work across files

An imported function keeps its `needs` and `fails`. If you forget to handle one of its errors, it is the same mistake as in your own file:

```python order.nrv
import pricing

count = pricing.parse_count("two")
print(count)
```

```text nerve run order.nrv
check error: pricing.parse_count() can fail with BadCount. Handle it: add ? to pass the error up, ?? to use a fallback, or try to look at the error
  --> order.nrv:3:17
   |
 3 | count = pricing.parse_count("two")
   |                 ^
1 problem found in order.nrv
```

## A module in the wrong place

```python lost.nrv
import prices
```

```text nerve run lost.nrv
import error: can't find prices.nrv next to lost.nrv
  --> lost.nrv:1:1
   |
 1 | import prices
   | ^
```

There are no folders in an import and no packages to install. Everything a program needs is in its own folder.
