# Methods

Text, lists and maps have methods: functions that you call on a value, with a point in between. Numbers, bools and structs have none.

## Text

Text never changes. Every method gives you something new.

### upper

`text.upper()` is the text in capital letters.

```python values
"Nerve".upper()  # "NERVE"
```

### lower

`text.lower()` is the text in small letters.

```python values
"Nerve".lower()  # "nerve"
```

### strip

`text.strip()` is the text without the spaces, tabs and new lines at both ends.

```python values
"  hi there \n".strip()  # "hi there"
```

### lines

`text.lines()` splits the text into its lines. A new line at the very end doesn't start another one.

```python values
"one\ntwo\n".lines()  # ["one", "two"]
"".lines()  # []
```

### split

`text.split()` gives the words of the text. `text.split(separator)` splits it at every `separator`.

```python values
" to  be or".split()  # ["to", "be", "or"]
"a,b,,c".split(",")  # ["a", "b", "", "c"]
```

### replace

`text.replace(old, new)` puts `new` wherever `old` was.

```python values
"a-b-c".replace("-", "+")  # "a+b+c"
"banana".replace("an", "")  # "ba"
```

### contains

`text.contains(part)` is `true` if `part` is somewhere in the text. `part in text` is the same.

```python values
"hello".contains("ell")  # true
```

### starts_with

`text.starts_with(part)` is `true` if the text begins with `part`.

```python values
"hello".starts_with("he")  # true
```

### ends_with

`text.ends_with(part)` is `true` if the text ends with `part`.

```python values
"notes.txt".ends_with(".txt")  # true
```

### find

`text.find(part)` is the position where `part` first starts, or -1 if it isn't there. The first letter is at position 0.

```python values
"hello".find("l")  # 2
"hello".find("x")  # -1
```

### slice

`text.slice(start)` is the text from position `start` on. `text.slice(start, end)` stops before `end`. Negative positions count from the end, and positions that are too far are fine.

```python values
"hello".slice(1)  # "ello"
"hello".slice(1, 3)  # "el"
"hello".slice(-3)  # "llo"
"hello".slice(0, 99)  # "hello"
```

### is_empty

`text.is_empty()` is `true` for `""`.

```python values
"".is_empty()  # true
" ".is_empty()  # false
```

## Lists

`push`, `pop`, `insert`, `remove_at`, `reverse` and `sort` change the list itself. The others leave it alone.

### push

`list.push(item)` adds an item at the end. Python calls this `append`.

```python values
xs = [1, 2]
xs.push(3)
xs  # [1, 2, 3]
```

### pop

`list.pop()` takes the last item off the list and gives it to you. Using it on an empty list is a mistake.

```python values
xs = [1, 2, 3]
xs.pop()  # 3
xs  # [1, 2]
```

### insert

`list.insert(position, item)` puts an item before the one at `position`. The length of the list is fine too, and adds it at the end.

```python values
xs = ["a", "c"]
xs.insert(1, "b")
xs  # ["a", "b", "c"]
```

### remove_at

`list.remove_at(position)` takes out the item at `position` and gives it to you.

```python values
xs = ["a", "b", "c"]
xs.remove_at(0)  # "a"
xs  # ["b", "c"]
```

### contains

`list.contains(item)` is `true` if an item of the list is equal to `item`. `item in list` is the same.

```python values
[1, 2, 3].contains(2)  # true
[[1], [2]].contains([2])  # true
```

### index_of

`list.index_of(item)` is the position of the first item that is equal to `item`, or -1.

```python values
["a", "b", "b"].index_of("b")  # 1
["a"].index_of("z")  # -1
```

### join

`list.join(separator)` makes one text of all items, with `separator` between them. Items that aren't text are shown as `print` would.

```python values
["a", "b", "c"].join("-")  # "a-b-c"
[1, 2].join("")  # "12"
```

### reverse

`list.reverse()` turns the list around.

```python values
xs = [1, 2, 3]
xs.reverse()
xs  # [3, 2, 1]
```

### sort

`list.sort()` puts the items in order, smallest first. Items that are equal keep their order. To get a sorted copy, use [sorted](builtins.md#sorted).

```python values
xs = [3, 1, 2]
xs.sort()
xs  # [1, 2, 3]
```

### slice

`list.slice(start)` and `list.slice(start, end)` give a new list with a part of the items. They work like [slice for text](#slice).

```python values
[1, 2, 3, 4].slice(1, 3)  # [2, 3]
[1, 2, 3, 4].slice(-2)  # [3, 4]
```

### copy

`list.copy()` is a new list with the same items. Lists inside the list are still shared.

```python values
xs = [1, 2]
ys = xs.copy()
ys.push(3)
xs  # [1, 2]
```

### map

`list.map(f)` calls `f` with each item and gives a list of the results.

```python values
[1, 2, 3].map(lambda x: x * x)  # [1, 4, 9]
["a", "b"].map(repr)  # ["\"a\"", "\"b\""]
```

### filter

`list.filter(f)` gives a list of the items for which `f` gives `true`. `f` must give `true` or `false`.

```python values
[1, 2, 3, 4].filter(lambda x: x > 2)  # [3, 4]
```

### each

`list.each(f)` calls `f` with each item and gives nothing back.

```python each.nrv
["a", "b"].each(print)
```

```text nerve run each.nrv
a
b
```

## Maps

Keys stay in the order in which they were added. Set a value with `map[key] = value`.

### get

`map.get(key)` is the value for `key`, or `nil` if the key isn't there. `map.get(key, other)` gives `other` in that case.

```python values
m = {"a": 1}
m.get("a")  # 1
m.get("b")  # nil
m.get("b", 0)  # 0
```

### contains

`map.contains(key)` is `true` if the key is there. `key in map` is the same.

```python values
{"a": nil}.contains("a")  # true
```

### remove

`map.remove(key)` takes out a key and gives you its value, or `nil` if it wasn't there.

```python values
m = {"a": 1, "b": 2}
m.remove("a")  # 1
m.remove("z")  # nil
m  # {"b": 2}
```

### keys

`map.keys()` is a list of the keys.

```python values
{"a": 1, "b": 2}.keys()  # ["a", "b"]
```

### values

`map.values()` is a list of the values.

```python values
{"a": 1, "b": 2}.values()  # [1, 2]
```

### items

`map.items()` is a list of `[key, value]` lists.

```python values
{"a": 1, "b": 2}.items()  # [["a", 1], ["b", 2]]
```
