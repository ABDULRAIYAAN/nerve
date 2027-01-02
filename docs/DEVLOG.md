# Devlog

## 2026-12-31

Started Nerve. The idea comes from Blood: a function should say what it touches. I wanted that idea in a language that reads like Python.

Built the whole first version today: a lexer that turns indentation into indent/dedent tokens, a recursive descent parser, a tree-walking interpreter, and `test` blocks with an assert that prints both sides of a comparison.

The main feature is services. `needs Fs` in a signature says a function reads or writes files, and `provide MemFs:` swaps in an in-memory file system for a block. Tests start with no services at all, so a test can't touch the real disk by accident. Errors work the same way: `fails NotFound` lists them, and callers must handle them with `?`, `??` or `try`. A checker runs before the program and catches a missing `needs`, an unhandled error or a misspelt name, with the line and the fix.

One design choice I changed during the day: `??` first had the lowest precedence, so `f() ?? -1 == -1` meant `f() ?? (-1 == -1)` and a test passed by accident. Now `??` binds tighter than comparisons, like in Kotlin and Swift.

Then I added property tests. `test "x" for rows in ints(0, 1000):` runs the body with 100 generated inputs and shrinks a failure. My first int shrinker only tried 0, half and x-1, and it got stuck: from 401, both 200 and 400 pass the page-count test, so it stopped at 401. I switched to the QuickCheck approach (x minus the gap, half the gap, a quarter, down to 1) and now it reaches rows = 1 for every seed I tried. For a dedupe bug it shrinks a 14-item list to [0, 1, 0].

Also added lambdas, since property tests are much nicer with `xs.filter(lambda x: x > 2)`.

Last build of the day: services you declare yourself. `service Mailer:` lists operations with their `fails`, and `layer FakeMailer for Mailer:` implements them. A layer can keep state (a list of sent mails), take arguments (`FixedUsers({1: "ada@example.com"})`) and need other services (`layer FileMailer for Mailer needs Fs:`). Every `provide` builds a fresh instance of the layer, so tests never share state. I added `provide FakeMailer as mail:` because without it a test had no way to look at what the fake recorded.

The checker now knows about user services too: a layer must implement every operation with the same number of parameters, may only fail with errors the service lists, and a layer's own needs have to be provided by the code around the `provide` or by another layer in the same `provide`.

Then structs and `match`. `struct User:` lists typed fields, with optional defaults. A default is worked out fresh for every new value, so `tags: list = []` never shares one list between two users (the classic Python trap). Named arguments work for structs and for my own functions.

`match` tries cases in order. I kept the patterns small: literals, `a | b`, `_`, a lowercase name that captures the value, a capitalized name that matches a struct or an error with that name, and struct patterns like `User(name=n, age=a)`, all with optional `if` guards. One choice I made on purpose: a capture like `case x:` does not catch errors, only `_` or the error's name does. Otherwise `match try load(p):` with a `case text:` branch would quietly catch an IoError as if it were text.

Then a REPL and a browser playground. The REPL checks each snippet together with everything typed before it, so earlier names are known, but only runs the new lines. The playground is the same interpreter compiled to WebAssembly (3.8 MB). Two things made it safe to run strangers' code: a sandbox mode that provides an in-memory file system instead of the real one, and a step limit so `while true:` stops with a message instead of freezing the tab. The run happens in a goroutine that resolves a JavaScript Promise, so `Clock.sleep` doesn't block the browser's event loop.

## 2027-01-01

Added a static type checker. Nerve stays dynamically typed, so the checker has one hard rule: report only what is certain. Every expression gets a type or "unknown", and unknown never produces an error. Types come from literals, annotated parameters, return types, struct fields and a table of built-ins.

Variables were the tricky part. A variable can hold an int on one line and a str later, and in a loop a later line can change what an earlier line sees. So the checker first walks each function body twice just to learn variable types, and any variable given two different types becomes unknown. Only then does it check. A name that is ever used as a parameter or variable is not trusted to mean the function of the same name.

To keep myself honest I wrote a file of about 60 lines of tricky but valid code (reassigned variables, int passed to float, shadowed function names, lambdas, property-test inputs) that must produce zero errors, next to a file of 11 real mistakes that must all be caught. Both run as Go tests, along with every example.

Then modules. `import pricing` loads `pricing.nrv` from the same folder and `from pricing import Item` brings names in directly. A loader reads the whole import graph first, in dependency order, and reports a loop with its path (a -> b -> c -> b). Each module runs once, in its own top-level scope, so its functions see their own globals.

The part I cared about was keeping the checks whole across files. The checker now knows every service a module declares, even ones that aren't imported, so `needs` still lines up when one file calls a function from another. `pricing.parse_qty()` without handling `BadQty` is caught just like a local call, and a mistake inside an imported file is reported with that file's name and line.

Last one today: `nerve fmt`. Printing the syntax tree back out would lose comments, so the formatter works from the tokens line by line instead: it sets each line's indentation from the real block depth, rebuilds spacing from a few rules (space around operators, none inside brackets, none around `=` in named arguments, a minus after an operator is a sign), and puts trailing comments back two spaces after the code. The rule that makes it safe: before writing anything it lexes the new text and checks that every token is the same as before. If formatting would change what the code means, it refuses and leaves the file alone.

The first version put a comment that sat between two functions inside the function above it. Comments on their own line now follow whichever neighbouring line they were indented like.

Then editor support. `editors/vscode/` is a small VS Code extension: a TextMate grammar that colours keywords, services, types, test names and the `{expressions}` inside strings, plus rules to indent after a line ending in `:` and to fold blocks. I tested the grammar by running it through the same tokenizer VS Code uses and checking the scope of every piece of a sample file. The playground got a format button too, running the same formatter in the browser.

Evening: the bytecode compiler and a stack VM. Until now Nerve walked the syntax tree, so every time a loop turned it looked up each variable by name in a map, and every call built a new map for its variables. The compiler does that work once. Each variable gets a numbered slot on the stack, and the VM just runs a list of small instructions.

The awkward variables are the ones an inner function uses, because the inner function can outlive the call. Those get a cell on the heap that both functions share. Nerve has one more twist: a name read before it is assigned in a function means the outer variable, and that can depend on which branch ran. So a slot can be "not set yet", and then the VM follows a list of other places the name could come from.

The tree-walker stays as the reference. The tests run every example, every interpreter test and 4,000 random programs on both engines and compare everything a user can see, including where errors point. To check that these tests can fail, I broke the VM on purpose in nine places. Seven were caught, and the other two turned out to be changes that give the same results.

My first VM was only 1.7x to 3.5x faster, and plain loops were the disappointing part. The profiler showed Go saving about 17 variables to memory on every instruction, because a call could change any of them. Splitting the loop in two, an outer one per function call and an inner one per instruction, brought it to 1.9x on maps and text, 2.5x to 2.8x on loops, lists, structs and lambdas, and 5.1x on function calls.

Comparing two engines also made me look hard at the first one, and I found four old bugs. `xs[next()] += 1` called `next()` twice. Struct defaults and layers from an imported file looked names up in the main program instead of their own file. `range()` with two very far apart numbers crashed Nerve itself. And an error inside an imported file was shown with the main file's name. All four are fixed.

One more thing from trying the playground build in Node: endless recursion used to crash the page there, because every Nerve call was also a call in the browser's small stack. In the VM a call is just another frame in a list, so it now stops with a normal error. Calls that go through Go code, like a function given to `map()`, still use the browser's stack, so the playground stops those at 500 deep. A struct whose default value makes another one of itself crashed Nerve everywhere; that is now an error too.

## 2027-01-02

`race` and `parallel`. Each line in the block is a branch. `parallel` waits for all of them, `race` for the first, and when a branch leaves the block with `return`, `fail` or `?` the others are cancelled. I added `do:` for branches that need more than one line, because a time limit is "sleep, then fail" and that is two lines.

The main decision was when a branch can be interrupted. I settled on: only at a service call. Nerve already makes everything that touches the outside world a service, so that is exactly where waiting happens, and between two service calls a branch can't be disturbed. It also means the scheduler is small. Every branch is a goroutine, but there is one turn that gets handed around, so only one of them ever touches the interpreter. The downside is honest and in the README: waiting overlaps, calculations don't get faster.

Because one function decides who goes next, tests can control it. A test with branches runs 100 times, first in the written order and then with the turns picked by the seed. When one fails, Nerve prints the last service calls in the order they happened. My test case is the classic one, two visitors who both read the counter before either writes it, and the printout makes the bug obvious. As a property test with a withdrawal from an account of 100, it shrinks to 51 for all ten seeds I tried, which is the smallest amount that can be taken twice.

Time was fun. On a `FixedClock`, a sleeping branch waits until every branch is asleep, and then the clock jumps to the first one that wakes. So a 90 ms and a 60 ms wait together take 90 ms on the test clock and nothing in real life. 100 orders of such a test take about 6 ms.

Running a test 100 times caused a problem I hadn't thought of: a test that pushes to a top-level list would find the leftovers of its last run. Now the contents of top-level lists, maps and structs are put back before every run. That also keeps separate tests from affecting each other, which they could before.

Branches share the variables of their function, so `a = load("a")` in a branch just works after the block. The checker makes sure two branches of a `parallel` don't change the same variable, and that one doesn't read what another changes. In the VM those variables needed the same cells that inner functions use, plus one new instruction to write to them.

The random program test now writes branches too, and both engines agree on all 4,000, including the order of the service calls. I also broke the scheduler on purpose in twelve places. The tests caught ten. The other two were a count of live branches that never went down and maps that weren't put back, and both have tests now. Everything passes with Go's race detector.

Then the docs site, the last item on the roadmap. The pages are Markdown in `docs/pages`, which GitHub can show as they are, and a small Go program turns them into a website. I wrote the Markdown reader myself. It only knows the parts I use and stops on anything else, which turned out to be useful, because a typing mistake can't end up on the site.

I didn't want docs that slowly stop being true. So after a sample comes the command and what it prints, and a test runs that command and compares. Another test reads the names of the methods out of the interpreter's source and looks for a heading for each one, and the same goes for built-ins, services, layers, keywords and command line options. I checked these tests by breaking the docs and the code in eleven ways, and all eleven were caught. There are 15 pages with 208 blocks of code and output, and nearly all are checked this way. The exceptions are the install commands.

The colours follow the language. Only two things in the code have one: blue for what a function touches, red for how it can fail. Everything else is plain. The samples are coloured by Nerve's own lexer, so they can't disagree with the language. Each program that fits in one file has a link that opens it in the playground, with the code in the address, and it doesn't run until you click.

Writing things down is a good way to find bugs. I wrote that fallbacks can be chained, tried `parse_int(a) ?? parse_int(b) ?? 0`, and the checker rejected it. I wrote that `Fs.exists` works for folders, and `MemFs` said no where the real disk says yes. That one is bad for a fake, so now a test makes the same calls on both and compares. `int()` of a huge float came out negative. And `True` got the hint "did you mean 'type'?", when `true` is what anyone from Python needs. All fixed.

Evening: 1.0. The roadmap was done, so this was a day for breaking things. I wrote fuzz tests, which are Go tests that make up their own input and keep whatever reaches new code. Random letters rarely get past the lexer, so there are three kinds of input: random text, random words of the language, and real programs with a few words swapped for others of the same sort. The last kind was the most useful, because nearly valid code gets furthest.

The worst thing came before the fuzzer even started. A line of three million `(` crashed Nerve with a Go stack overflow, and so did a long enough `1 + 1 + 1`. Each bracket is a call in the parser, and a long sum is a deep tree for every stage after it. Now the parser counts both. 200 levels and 2,000 parts are allowed, and I checked that programs right at the limit still run in the WebAssembly build in Node, where the stack is much smaller.

Other things that came out: a backslash at the end of a line gave an error at column -1. Files saved by some Windows editors start with an invisible mark, and Nerve refused them. A Latin-1 file was accepted, and its accented letters came out broken. `nerve fmt` refused `x? ?`, because without the space it means something else. Comparing two lists that contain themselves crashed, and printing one that contains itself four times would have taken 4 to the power of 20 steps. A layer whose body provides the same layer never stopped starting.

In the last rounds, the fuzzer tried 1.7 million texts on the lexer, 2.4 million on the parser, 4.1 million on the formatter, and sent 1.1 million programs through everything, both engines included, without finding anything new. Many of those stop at a syntax error. That doesn't mean there is nothing left, only that the easy ones are gone.

Then I read the README as if I had never seen Nerve, in an empty folder, and typed every command in it. `nerve test examples -k clock` found no tests, because none has "clock" in its name. `nerve test a.nrv b.nrv` quietly tested only the second file. A misspelt option was taken for a file name. Pasting a list over four lines into the prompt gave three errors. All fixed, and the samples in the README are now run by the same test as the docs, so it can't go stale without a test failing.

The README also promised that the playground stops programs that never end. That was true for loops, but `s = s + s` forty times used up the memory and killed the page. There is a memory budget now, next to the step limit. The two engines have to agree on that too, and at first they didn't: `for i in range(200000)` makes a list in the tree-walker and none in the VM. The fuzzer found that one within a second.

Checking how fast it is after all this, side by side with this morning's version: within 4% on all six programs, some up and some down.
