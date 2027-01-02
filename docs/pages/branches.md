# Race and parallel

`parallel` and `race` do several things at the same time. Each line in the block is a branch.

## parallel

`parallel` starts all its branches and goes on when every one of them is done.

```python front.nrv
service Web:
    def get(site: str) -> str

layer SlowWeb(delays: map) for Web needs Clock:
    def get(site) -> str:
        Clock.sleep(delays[site])
        return "news from {site}"

def front_page() -> list needs Web:
    parallel:
        world = Web.get("world")
        sport = Web.get("sport")
    return [world, sport]

test "takes as long as the slowest site":
    provide FixedClock(0), SlowWeb({"world": 90, "sport": 60}):
        assert front_page() == ["news from world", "news from sport"]
        assert Clock.now() == 90
```

```text nerve test front.nrv
front.nrv
  PASS  takes as long as the slowest site 100 orders, 3.5ms
1 passed, 0 failed in 3.7ms
```

One after the other, the two sites would take 150 milliseconds. Together they take 90. `world` and `sport` are ordinary names of the function, and you can use them after the block.

On a `FixedClock`, time only moves when every branch is asleep. So this test doesn't wait, and gives the same answer on any computer.

## race

`race` goes on as soon as the first branch is done, and cancels the others.

```python mirror.nrv
service Web:
    def get(site: str) -> str

layer SlowWeb(delays: map) for Web needs Clock:
    def get(site) -> str:
        Clock.sleep(delays[site])
        return "news from {site}"

def fastest() -> str needs Web:
    race:
        return Web.get("world")
        return Web.get("mirror")

def get_within(site: str, ms: int) -> str needs Web, Clock fails TooSlow:
    race:
        return Web.get(site)
        do:
            Clock.sleep(ms)
            fail TooSlow("{site} took more than {ms} ms")

provide SlowWeb({"world": 90, "mirror": 20}):
    print(fastest())
    print(get_within("world", 30) ?? "gave up")
```

```text nerve run mirror.nrv
news from mirror
gave up
```

A race against the clock makes a time limit. `do:` turns several lines into one branch.

## Leaving the block

When a branch uses `return`, `fail` or `?`, it leaves the function, and the other branches are cancelled. This is the same in `race` and `parallel`:

```python cancel.nrv
def check(name: str, ms: int, ok: bool) needs Clock fails Broken:
    Clock.sleep(ms)
    print(name, ok)
    if not ok:
        fail Broken(name)

def check_all() needs Clock fails Broken:
    parallel:
        check("disk", 10, true)?
        check("network", 20, false)?
        check("printer", 30, true)?

r = try check_all()
print(r.name, r.message)
```

```text nerve run cancel.nrv
disk true
network false
Broken network
```

The printer is never checked. A block never leaves anything running behind it.

A cancelled branch stops at the service call it is waiting for. It doesn't get to do anything else.

## What branches can do to each other

Only one branch runs at a time. It keeps going until it calls a service, and then another one may get its turn. This means:

- Waiting overlaps, and that is where most programs spend their time. Calculating doesn't get faster, because all branches share one processor core.
- Nothing can happen between two lines that don't call a service.
- Between two service calls, anything can happen.

Two branches of a `parallel` can't set the same name, and one can't read a name that another one changes. The result would depend on which is faster, so it is a mistake:

```python same.nrv
def load(name: str) -> int needs Clock:
    Clock.sleep(10)
    return len(name)

def both() -> int needs Clock:
    parallel:
        size = load("first")
        size = load("second")
    return size
```

```text nerve check same.nrv
check error: two branches of this parallel change 'size', so its value depends on which one is last. Use a different name in each branch
  --> same.nrv:8:9
   |
 8 |         size = load("second")
   |         ^
1 problem found in same.nrv
```

Adding to the same name with `+=` is fine, because the sum is the same in any order.

## Tests try many orders

Code that does several things at once often works 99 times and fails the next. So Nerve runs a test with branches 100 times, and lets the branches take turns in a different order each time. Here two visitors arrive at once:

```python visits.nrv
def add_visit() needs Fs:
    count = parse_int(Fs.read_text("visits.txt") ?? "0") ?? 0
    Fs.write_text("visits.txt", "{count + 1}") ?? nil

test "two visitors at once":
    provide MemFs:
        parallel:
            add_visit()
            add_visit()
        assert Fs.read_text("visits.txt")? == "2"
```

```text nerve test visits.nrv --seed 7
visits.nrv
  FAIL  two visitors at once
        failed in order 1 of 100
        replay: nerve test visits.nrv -k "two visitors at once" --seed 7
        what happened, in order:
          the branch on line 8 calls Fs.read_text (line 2)
          the branch on line 9 calls Fs.read_text (line 2)
          the branch on line 8 calls Fs.write_text (line 3)
          the branch on line 9 calls Fs.write_text (line 3)
        assertion failed: "1" == "2" is false
          --> visits.nrv:10:9
            |
         10 |         assert Fs.read_text("visits.txt")? == "2"
            |         ^
0 passed, 1 failed in 340µs
```

The list shows what happened. Both visitors read the old number before either one wrote the new one, so one visit got lost.

A seed decides the orders, so the same seed always gives the same failure. You can fix the code and run the exact same case again.

Here the fix is to make adding a visit one operation of a service. Nothing can come in between, because a layer that doesn't call other services does its work in one turn:

```python counter.nrv
service Visits:
    def add()

layer CountedVisits for Visits:
    count = [0]

    def add():
        count[0] += 1

test "two visitors at once":
    provide CountedVisits as visits:
        parallel:
            Visits.add()
            Visits.add()
        assert visits.count == [2]
```

```text nerve test counter.nrv
counter.nrv
  PASS  two visitors at once 100 orders, 3.8ms
1 passed, 0 failed in 4.0ms
```

A test that waits for the real clock or uses the real disk runs once.
