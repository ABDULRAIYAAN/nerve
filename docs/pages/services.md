# Services

A service is something outside your program that a function can use. A function lists the services it uses with `needs`.

Nerve has four built-in services: `Fs` for files, `Clock` for the time, `Random` for randomness and `Env` for environment variables. [Built-in services](builtin-services.md) lists everything they can do. You can also [make your own](#your-own-services).

## needs

```python notes.nrv
def add_note(text: str) needs Fs, Clock:
    Fs.append_text("notes.txt", "{Clock.now()} {text}\n") ?? nil

def note_count() -> int needs Fs:
    text = Fs.read_text("notes.txt") ?? ""
    return len(text.lines())

add_note("buy milk")
add_note("call Grace")
print(note_count())
```

```text nerve run notes.nrv
2
```

A function also needs what the functions it calls need. If `report` calls `note_count`, then `report` needs `Fs` too:

```python report.nrv
def note_count() -> int needs Fs:
    text = Fs.read_text("notes.txt") ?? ""
    return len(text.lines())

def report() -> str:
    return "You have {note_count()} notes"

print(report())
```

```text nerve run report.nrv
check error: report() calls note_count(), which needs Fs, so report() must say so too. Add `needs Fs` after the parameters
  --> report.nrv:6:12
   |
 6 |     return "You have {note_count()} notes"
   |            ^
1 problem found in report.nrv
```

So the first line of a function tells the whole story, however deep the calls go. Code outside any function can use the built-in services without listing them.

## provide

What does the work of a service is called a layer. `nerve run` starts your program with the real layers. `provide` puts other ones in their place for a block of code:

```python layers.nrv
def today() -> int needs Clock:
    return Clock.now() / 86400000

provide FixedClock(0):
    print("day", today())
    provide FixedClock(86400000 * 3):
        print("day", today())
    print("day", today())
```

```text nerve run layers.nrv
day 0
day 3
day 0
```

Everything that runs inside the block uses the new layer, also in functions it calls. After the block, the old one is back. `provide MemFs, FixedClock(0):` sets several at once.

## Tests start with nothing

A test has no services until it provides them. Forget one, and the check tells you:

```python forgot.nrv
def is_late(due: int) -> bool needs Clock:
    return Clock.now() > due

test "late after the due time":
    assert is_late(100)
```

```text nerve test forgot.nrv
check error: is_late() needs Clock, but this test doesn't provide it. Wrap the code in `provide FixedClock(0):`
  --> forgot.nrv:5:12
   |
 5 |     assert is_late(100)
   |            ^
1 problem found in forgot.nrv
0 passed, 0 failed, 1 file didn't load in 136µs
```

This is why a Nerve test can't overwrite a real file or fail because it ran at midnight.

```python forgot.nrv
def is_late(due: int) -> bool needs Clock:
    return Clock.now() > due

test "late after the due time":
    provide FixedClock(100):
        assert is_late(100) == false
        Clock.sleep(1)
        assert is_late(100)
```

```text nerve test forgot.nrv
forgot.nrv
  PASS  late after the due time 6µs
1 passed, 0 failed in 194µs
```

On a `FixedClock`, `sleep` moves the time forward and doesn't wait.

## Your own services

Make a service for anything your code talks to: mail, payments, a database, another program. First list what it can do. Then write a layer for it.

```python mail.nrv
service Mailer:
    def send(to: str, text: str) fails Bounced

layer FileMailer for Mailer needs Fs:
    def send(to, text) fails Bounced:
        if not to.contains("@"):
            fail Bounced("{to} is not an address")
        Fs.append_text("outbox.txt", "to {to}: {text}\n") ?? nil

layer FakeMailer for Mailer:
    sent = []

    def send(to, text) fails Bounced:
        sent.push(to)

def welcome(email: str) -> bool needs Mailer:
    return not is_error(Mailer.send(email, "Welcome!"))

provide FileMailer:
    print(welcome("ada@example.com"), welcome("nowhere"))
outbox = Fs.read_text("outbox.txt") ?? "nothing sent"
print(outbox.strip())

test "sends one welcome mail":
    provide FakeMailer as mail:
        assert welcome("ada@example.com")
        assert mail.sent == ["ada@example.com"]
```

```text nerve run mail.nrv
true false
to ada@example.com: Welcome!
```

```text nerve test mail.nrv
mail.nrv
  PASS  sends one welcome mail 4µs
1 passed, 0 failed in 372µs
```

- The `service` lists operations: their parameters, results and errors. It has no code.
- A `layer` has a `def` for each operation. It can have its own names, like `sent`, and its own `needs`.
- Every `provide` starts a fresh layer, so nothing is left over from the test before.
- `as mail` gives the layer a name in the block. With it, a test can look at what happened inside.

`welcome` doesn't know which mailer it gets. It only says that it needs one.

There is no real layer for your own services until you write one, so your program has to `provide` it.

## Layers with arguments

A layer can take arguments, like `FixedClock(0)` does:

```python rates.nrv
service Rates:
    def rate(currency: str) -> float fails NoRate

layer FixedRates(rates: map) for Rates:
    def rate(currency) -> float fails NoRate:
        if currency not in rates:
            fail NoRate(currency)
        return rates[currency]

def convert(amount: float, to: str) -> float needs Rates fails NoRate:
    return amount * Rates.rate(to)?

test "converts with today's rate":
    provide FixedRates({"MYR": 4.5}):
        assert convert(10, "MYR")? == 45.0

test "a currency without a rate":
    provide FixedRates({}):
        r = try convert(10, "XYZ")
        assert r.name == "NoRate"
```

```text nerve test rates.nrv
rates.nrv
  PASS  converts with today's rate 6µs
  PASS  a currency without a rate 1µs
2 passed, 0 failed in 277µs
```

## Layers that need services

If a layer has `needs`, something has to provide that service too. It can be another layer in the same `provide`, or the code around it. `provide MemFs, FileMailer:` runs the file mailer from above on a file system in memory.

Nerve checks that every layer has all the operations of its service, with the same number of parameters and no errors that the service doesn't list.
