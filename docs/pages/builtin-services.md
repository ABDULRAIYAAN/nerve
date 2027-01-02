# Built-in services

Four services come with Nerve. Each has a real layer, which `nerve run` uses, and one for tests. [Services](services.md) explains how `needs` and `provide` work.

| Service | For | Real layer | Layer for tests |
|---|---|---|---|
| [Fs](#fs) | files | `RealFs` | `MemFs` |
| [Clock](#clock) | the time | `SystemClock` | `FixedClock(ms)` |
| [Random](#random) | randomness | `SystemRandom` | `SeededRandom(seed)` |
| [Env](#env) | environment variables | `RealEnv` | `FakeEnv(map)` |

## Fs

The file system. A path like `"notes.txt"` is looked up from the folder you run `nerve` in.

```python files.nrv
provide MemFs:
    Fs.write_text("notes/a.txt", "one\n")?
    Fs.append_text("notes/a.txt", "two\n")?
    Fs.write_text("notes/b.txt", "three\n")?
    print(Fs.read_text("notes/a.txt")?.lines())
    print(Fs.list("notes")?)
    Fs.delete("notes/b.txt")?
    print(Fs.exists("notes/a.txt"), Fs.exists("notes/b.txt"))
    r = try Fs.read_text("notes/b.txt")
    print(r.name, r.message)
```

```text nerve run files.nrv
["one", "two"]
["a.txt", "b.txt"]
true false
NotFound notes/b.txt
```

### Fs.read_text

`Fs.read_text(path)` gives everything in a file as text. Fails with `NotFound` if there is no such file, and `IoError` if it can't be read.

### Fs.write_text

`Fs.write_text(path, text)` writes a file. If it exists already, what was in it is gone. Fails with `IoError`, for example when the folder doesn't exist.

### Fs.append_text

`Fs.append_text(path, text)` adds text to the end of a file, and makes the file if there is none. Fails with `IoError`.

### Fs.exists

`Fs.exists(path)` is `true` if there is a file or folder with that path. It can't fail. A file can disappear right after you ask, so it is often better to read it and handle `NotFound`.

### Fs.delete

`Fs.delete(path)` deletes a file. Fails with `NotFound` if there is none, and `IoError` if it can't be deleted.

### Fs.list

`Fs.list(path)` is a sorted list of the names in a folder, files and folders together. `"."` is the current folder. Fails with `NotFound` if there is no such folder, and `IoError` if it can't be read.

### RealFs

The real disk. It is what `nerve run` uses, so you hardly ever name it.

### MemFs

An empty file system in memory, which is gone after the block. It has no real folders: writing `"notes/a.txt"` works right away, and `notes` exists for as long as there is a file in it.

## Clock

The time, in milliseconds.

```python clock.nrv
provide FixedClock(1000):
    print(Clock.now())
    Clock.sleep(250)
    print(Clock.now())
```

```text nerve run clock.nrv
1000
1250
```

### Clock.now

`Clock.now()` is the number of milliseconds since the start of 1970, in UTC. Divide by 1000 for seconds and by 86400000 for days.

### Clock.sleep

`Clock.sleep(ms)` waits. In a branch of [race or parallel](branches.md), the other branches go on in the meantime.

### SystemClock

The real clock. It is what `nerve run` uses.

### FixedClock

`FixedClock(ms)` starts at a time you choose and stands still. `Clock.sleep` moves it forward without waiting. With branches, it moves when all of them are asleep.

## Random

Randomness, good enough for games and tests. Don't use it for passwords or keys.

```python random.nrv
provide SeededRandom(42):
    dice = range(5).map(lambda i: Random.int(1, 6))
    print(dice)
    print(Random.choice(["tea", "coffee"])?)
    print(Random.shuffle([1, 2, 3, 4]))
    print(Random.float() < 1)
```

```text nerve run random.nrv
[4, 4, 1, 6, 2]
coffee
[3, 1, 2, 4]
true
```

### Random.int

`Random.int(lo, hi)` is a whole number from `lo` to `hi`, both included.

### Random.float

`Random.float()` is a number from 0 up to 1, without 1 itself.

### Random.choice

`Random.choice(list)` is one of the items of a list. Fails with `Empty` if the list has none.

### Random.shuffle

`Random.shuffle(list)` is a new list with the same items in a random order.

### SystemRandom

Different numbers in every run. It is what `nerve run` uses.

### SeededRandom

`SeededRandom(seed)` gives the same numbers for the same seed, every time.

## Env

Environment variables: settings that a program gets from the system it runs on.

```python env.nrv
def port() -> int needs Env:
    return parse_int(Env.get("PORT") ?? "") ?? 8080

test "uses the variable if it is set":
    provide FakeEnv({"PORT": "9000"}):
        assert port() == 9000

test "uses 8080 if not":
    provide FakeEnv({}):
        assert port() == 8080
```

```text nerve test env.nrv
env.nrv
  PASS  uses the variable if it is set 6µs
  PASS  uses 8080 if not 3µs
2 passed, 0 failed in 200µs
```

### Env.get

`Env.get(name)` is the value of a variable as text, or `nil` if it isn't set. It can't fail, and `??` works on `nil`, so `Env.get("PORT") ?? "8080"` is all you need.

### RealEnv

The real environment. It is what `nerve run` uses.

### FakeEnv

`FakeEnv(map)` has the variables in the map and no others.
