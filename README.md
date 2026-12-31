# mutate

![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white)
![License](https://img.shields.io/badge/license-BSD--3--Clause-blue)

**Prove that a test can fail.** Apply one exact source mutation, run the
suite, restore whatever happens — and exit 0 only when the suite went
**red**.

```console
$ mutate -file browse.go -name "mark repeats too" \
    -from 'if !n.Repeat {' -to 'if true {' \
    -- go test -run TestARepeatIsNot ./...
mutate: mark repeats too — caught
```

```sh
go install github.com/go-fleettools/mutate@latest          # one mutation
go install github.com/go-fleettools/mutate/mutsweep@latest # every refusal in a package
```

No dependencies beyond the standard library.

## `mutsweep`: the same question, of a whole package

`mutate` proves one test can fail. `mutsweep` asks it of every refusal in a
package: delete each one in turn, and say which ones nothing noticed.

```console
$ mutsweep -dir structured -files blob.go,cell.go -run-in . -- go test ./...
mutsweep: 38 refusals, 3m0s each at most, through "go test ./..."
[1/38] caught       blob.go:366  (size == 0) != (count == 0)  5s
[15/38] SURVIVED    blob.go:347  used <= 0  12s
...

38 mutations: 15 caught, 0 caught by PANIC, 21 not mutants, 2 survived, 0 hung, 0 unread

what nothing holds:
  SURVIVED   blob.go:347  used <= 0
  SURVIVED   cell.go:98   !ok
```

```sh
go install github.com/go-fleettools/mutate/mutsweep@latest
```

Over five runs on one project it put **574 guards** through that and found
**thirteen** no test held — including a decoder that panics on a peer's
bytes once its bound is gone.

### Answering a report: `-only`

A sweep is the slow half. The half that happens over and over is the other one:
the report names survivors, tests get written for them, and the question becomes
whether those tests *kill* them — which is not the same question as whether they
pass. A test can be green because it holds the guard, or green because it never
reaches it.

```console
$ mutsweep -only map.go:163,map.go:628,map.go:856,map.go:861,map.go:1002 \
      -timeout 2m -- go test -count 1 ./...
mutsweep: 5 refusals, 2m0s each at most, through "go test -count 1 ./..."
[1/5] caught       map.go:163  op.Kind != MapSet && op.Kind != MapDelete && op.Kind != Map…  15s
[2/5] HUNG         map.go:628  last-had > uint64(len(m.pending))  no answer in 2m0s
[3/5] caught       map.go:856  !ok || below > MaxClock  14s
[4/5] SURVIVED     map.go:861  !ok  13s
[5/5] SURVIVED     map.go:1002  len(b) == 0  14s

5 mutations: 2 caught, 0 caught by PANIC, 0 not mutants, 2 survived, 1 hung, 0 unread
```

That is a real run, and it is the answer to a report: those five lines were
survivors of a 204-refusal sweep that took half an hour, tests were written for
three of them, and this re-asked the question in three minutes. It says the two
tests land, that the two left alone are still unheld — on purpose, each being the
same value by another line — and that one guard still has no answer at all.

Targets are spelled exactly as the report prints them, and `-only` reads only the
files it was given. The cost is one run of the command per target — about fifteen
seconds each here, plus whatever a `HUNG` one waits out — against a whole sweep's
half hour.

**A target that matches no refusal is an error naming the target.** An `-only`
list is written from a report and goes stale two ways — the file is edited after
the report, or the line is mistyped — and both otherwise end as a sweep of
nothing, which is the one result that reads like a clean one.

### A file the build excludes is not a file nothing covers

This is the one way a sweep can report a clean package it never compiled, and it
is silent.

A `//go:build js && wasm` file is not in a native build. The command does not
compile it, so deleting a refusal in it changes nothing the command can see, the
suite passes, and the verdict is **SURVIVED — nothing covers this**, when the
truth is that nothing *looked*. Measured on `go-crdt/collab`, whose root holds
286 refusals of which **41** are under that constraint: one of them deleted gave
`THE SUITE SURVIVED IT` after ninety-three seconds of running a suite that never
compiled the file.

So `mutsweep` reads `GOOS` and `GOARCH` the way the go tool does and asks the
same question about each file. **Naming a file is a claim about it**, so an
excluded one named in `-files` or `-only` is an error, with exit status 2:

```console
$ mutsweep -files peer_js.go -- go test ./...
mutsweep: the darwin/arm64 build excludes peer_js.go — a refusal there is not
compiled by the command, so deleting it changes nothing and every one would be
reported as SURVIVED when nothing looked. Sweep them with the platform set on BOTH
this command and the one it runs, and with a command that RUNS the tests rather
than one that only builds them ...
```

A directory sweep is not a claim about every file in it, so those are skipped —
and **named**, because skipping them quietly is how a campaign comes to believe it
covered a package it never compiled:

```console
$ mutsweep -dir . -- go test ./...
mutsweep: not swept, the darwin/arm64 build excludes them: bcast_js.go,
bcast_lock_js.go, peer_js.go, webrtc_js.go, websocket_js.go
mutsweep: 245 refusals, 5m0s each at most, through "go test ./..."
```

**Generated code is skipped, and named.** A file carrying Go's generated-code
marker ([go.dev/s/generatedcode](https://go.dev/s/generatedcode): a
`// Code generated ... DO NOT EDIT.` line before the first non-comment text, decided
by `go/ast.IsGenerated`) is not swept: no test of the repository that vendors a
protoc-gen-go file can hold guards in it, and the generator is tested by its own
project. The default sweep, `-tally` and `-hook` each print
`skipped (generated): admin.pb.go`. Naming such a file with `-files` or `-only` is an
error, never a silent sweep or a silent skip. A marker after the `package` clause
does not make a file generated.

286 before, 245 after, and the 41 accounted for by name rather than by a number
nobody can check.

### Planning a campaign, and auditing it: `-tally`

A package too big for one run is swept in chunks, and then the chunks have to be
checked against the package. **Adding them up does not do that.** `collab`'s root
was swept in three runs of 55, 61 and 32 refusals, and *"148 refusals, that closes
the root package"* was published — while the package holds **245**. Ninety-seven
refusals in eight files had been in no chunk at all, and the arithmetic could not
say so, because it never asked the package.

The total above is what caught it, afterwards. It says how many and never *which*,
so until now a chunk list could only be checked against a grep of the sweep's own
output — which is why the gap survived a check already written down as the remedy
for exactly this:

```console
$ mutsweep -dir . -tally
mutsweep: not swept, the darwin/arm64 build excludes them: bcast_js.go, ...
245 refusals in 22 file(s) of .
     31  wire.go
     25  dirstore.go
     24  server.go
     21  client.go
     17  follow.go
     ...
      2  backoff.go
```

It **runs nothing** — the first thing its test asserts, since a tally that swept
would cost what it exists to plan — and it needs no command. With `-files` it
counts what a chunk *will* sweep, so the comparison can be made before the hour is
spent rather than after the claim is published.

The advice in that message names a command that **runs** the tests, and the reason
is worth repeating: its first draft suggested `GOOS=js GOARCH=wasm go vet`, which
compiles the file — so the mutant is a real mutant — but cannot go red for any
mutation that still compiles. Every refusal came back `SURVIVED` in one second. A
sweep needs a command that *can* fail.

### Only what a change touches: `-diff <base-ref>`

`mutsweep -diff main -- go test ./...` keeps a refusal when any line of its span
(the whole `if` statement) intersects a hunk of `git diff -U0 <base>..HEAD`, or
when its file is new. The ref is resolved with `git rev-parse --verify`; a ref that
starts with `-`, or is no commit, exits 2, as does `-diff` with `-only`, and a
swept file with uncommitted edits (the line numbers would lie). It combines with
`-files`, `-sites` and `-mutate`. A deleted line next to a guard does not put the
guard in the diff.

Every summary line and `-tally` state the scope, `scope: diff <sha12>..<sha12>, N
of M refusals in the swept files` or `scope: whole files`; `-tally -diff` prints
per-file counts in the diff against the whole file. A diff with no refusal prints
`0 refusals in diff` and exits 0: nothing was swept and **no record is filed** — it
is not a clean sweep of the files. A diff-scoped record covers only the lines
swept, so it does not satisfy `-hook` for refusals outside the diff. `--help`
documents every exit code and suggests `-failfast` when the runner is `go test`.

### The suite is measured once, before anything is deleted

Two wrong answers come from not doing this, and the first is the worse.

**A sweep over an already-red suite reports every guard as caught.** The command
fails whatever is deleted, so every mutant looks held and the summary is the
strongest false reassurance there is: `0 survived`. This tool ran without that
check until 2026-10-11.

```console
$ mutsweep -dir . -- go test ./...
mutsweep: the command FAILS with nothing mutated, so every guard would be reported
as caught and the sweep would read as a clean one — fix the suite first
```

**A `HUNG` verdict is a statement about the time allowed.** The baseline is printed
on every run, and a timeout under three times it is refused, because a mutant that
merely makes the suite *slower* would be called `HUNG`:

```console
$ mutsweep -dir . -timeout 30s -- go test ./...
mutsweep: the suite takes 21.3s and -timeout is 30s, under 3 times it: a mutant that
merely makes the suite SLOWER would be reported HUNG, as six were on go-crdt/collab.
Use -timeout 1m4s or more
```

That floor is **not sufficient**, and the report says so rather than implying
otherwise. On `go-crdt/collab` the suite took 60s under a 5m timeout — five times
over, which the floor allows — and six mutants still came back `HUNG`, while a
legitimate **survivor in the same run took 4m22s**. Two of the six were then
`caught` in seconds by their own targeted test, so nothing was hanging; the suite
was finishing late. The ratio that mattered was the timeout over the slowest mutant
that *finished*, so that is what the report watches:

```
⚠ A mutant that ANSWERED took 4m22s of the 5m0s allowed, so the 6 HUNG above may be
slower rather than stuck. Re-run them alone against a test that names the guard:
  mutsweep -only backoff.go:14,backoff.go:26,… -timeout 20m -- <a command that exercises it>
```

The baseline costs one run of the command, against one per guard.

### Five verdicts, because two is not enough

| verdict | meaning |
| --- | --- |
| **caught** | the suite went red, and some test printed an assertion line (or nothing panicked): the guard is held |
| **caught by PANIC** | the suite went red, the output holds a runtime panic and no test printed an assertion line: held by luck, and **listed with the survivors** |
| **SURVIVED** | the suite stayed green: nothing holds it |
| **not a mutant** | neither mutation compiled (the deletion, then `false && (C)`, see below). Before the fallback this was often **half** of everything tried — 242 of 574 — and counting it either way is wrong |
| **HUNG** | no answer in time. The guard is load-bearing *and* nothing says so: a timeout names no cause and costs a runner its whole budget |
| **UNREAD** | the command's exit status says nothing about the mutation (runner down or busy, signal, unknown code, see below): no verdict, the sweep is incomplete, exit 5 |

`caught`, `caught by PANIC`, `SURVIVED` and `HUNG` are the ones that decide the
exit status: it is **non-zero** when anything survived, hung, or was caught only
by a panic, so a sweep can stand as a CI gate.

#### A non-zero exit is not always a failed test: UNREAD

`go test` prints a final `FAIL` status when a package test fails
([cmd/go, Test packages](https://pkg.go.dev/cmd/go#hdr-Test_packages); the page
gives no number, and the exit status 1 is what the tool does in practice).
A remote runner such as `offload test` exits 71 to 77 when its host is
unreachable, overloaded, out of slots, or spoke a bad protocol, from the
sysexits range 64 to 78 ([sysexits(3)](https://man.freebsd.org/cgi/man.cgi?query=sysexits)).
Reading those as "the suite went red" counted a mutant nobody ran as **caught**,
a false green. Now the exit status of the command is classified:

| status | read as |
| --- | --- |
| 0 | the suite passed: SURVIVED |
| in `-caught-exit` (default `1`) | a test failed: caught |
| in `-unread-exit` (default `64-78`; wins over `-caught-exit`) | **UNREAD**: says nothing about the mutation |
| killed by a signal, command not started, any other status (2, 99, 137...) | **UNREAD** |

Lists are comma-separated numbers and ranges (`64-78,137`); overlapping lists or a
malformed one are refused with exit 2. `mutate` itself exits **5** for an UNREAD
mutant. `mutsweep` then reports the sweep as **INCOMPLETE**: exit **5** (it outranks
survived), **no record is filed** (the older one is left alone, and the `-hook`
gate does not clear), and each unread guard is listed with the last lines of its
output. A baseline run with such a status is reported as infrastructure, not as
a red suite. A `HUNG` mutant keeps the per-mutant timeout behaviour.

**Limits, stated.** The status must reach `mutate` unwrapped.

- A wrapper that collapses statuses defeats the classification: `go run ./wrapper`
  exits 1 when its child exits 75, and `go test` exits 1 when its test binary is
  killed by SIGKILL or the OOM killer. `mutate` reads the go command's own
  output for these two: behind `go run` it classifies the `exit status N` line
  the go command prints for the child (no such line, and no build failure, is
  UNREAD: a child killed by a signal prints none), and for `go test` it requires
  positive evidence before status 1 is a failed test: a `--- FAIL` line, a
  `panic:` line, a `fatal error:` line (stack overflow, concurrent map writes),
  a failed-test `-json` event, or a package `FAIL<TAB>pkg<TAB>0.1s` line with no
  `signal:` line (code that calls `log.Fatal` prints only that; a killed binary
  prints the same line, but beside `signal: killed`). Without it the mutant is
  UNREAD. The go command is found at any position of the command, in command
  position only (a word of the form `NAME=value`, or a path such as `/src:/go`
  handed to `docker run`, is not it; the word must be followed by a go
  subcommand), so `env GOPATH=$HOME/go go test`, `nice go test` and `go -C dir
  test` are read too, as are `go1.N`, `go1.NrcM`, `gotip`, `GO.EXE` and
  `gotest`. A `TestMain` that calls `os.Exit(1)` (a database that cannot be
  reached) prints a package `FAIL` line like `log.Fatal`, and reads as caught.
  Any other wrapper (a shell script that exits 1 on any error, `make`)
  is not read and is trusted by `mutate`. `mutsweep` does not sweep with one: its
  command must be `go test` or `offload test` (see the recover() scan below),
  because a wrapper can set build flags the scan never sees. Behind `go run`, a
  child's `exit status 1` needs
  the same evidence as `go test` (a wrapper's build error or crash exits 1 too):
  a wrapper that fails silently is UNREAD.
- The evidence is TEXT a test can print: a test that prints `panic: x` at the
  start of a line and then gets killed reads as failed. It is exact only with
  `go test -json`, whose events carry the test's own result.
- `panic: test timed out` (`go test -timeout`) is no evidence: a slow suite is
  not a held guard, so it is UNREAD, even beside a panic line, even after a
  partial line (`working...panic: test timed out`). A test that printed
  `--- FAIL:` BEFORE the timeout did fail: that is a verdict. A binary ended by
  a signal (`signal: killed`, `SIGQUIT: quit`) is UNREAD before any
  `[build failed]` text is read.
- The output kept for the reading is capped at its first and last 1 MiB each.
  On a capped output, the package `FAIL` line alone is not evidence (the timeout
  panic that would withdraw it may be among the dropped bytes): only a failed
  test, a panic or a `fatal error:` that survived counts.
- A test binary run directly exits **2** on a panic. That is UNREAD unless you
  pass `-caught-exit 1,2`. mutsweep refuses a `-caught-exit` holding 64-78 or
  126 and above (a runner's or a shell's statuses, never a test's). Since
  mutsweep refuses a command that is not `go test` or `offload test`, a runner
  with statuses of its own reaches a sweep only through `offload test`.
- On Windows, statuses above 255 (NTSTATUS codes) cannot be listed and are
  UNREAD, and a killed process may exit 1.
- `mutate`'s own statuses are read first: status 5 is UNREAD whatever the
  command printed (the phrase "DID NOT COMPILE" in a suite's output does not turn
  it into "not a mutant"), and a status `mutate` does not define is UNREAD.

**Records.** A record now stores a schema `version` and the `caught` and `unread`
lists its sweep used. The `-hook` gate refuses a record whose `caught` list holds
a status in 64-78 or 126 and above, refuses a record with a newer schema than it
reads, and refuses a verdict it does not know. Records written before this
change have no version and are still accepted (a known transition: they may
hold false greens from the old reading, and cannot be told apart); re-sweep a
file to replace its record.

#### When the machine fails, there is no verdict

A full disk is not a mutant that does not compile. On 2026-11-27 a go-crdt/collab
sweep ran out of disk at mutant 72 of 493: the build cache could not be written,
414 mutants were reported "not a mutant", and four source files were left with
their guards deleted because every restore failed too. Now:

- an I/O failure (mutate exits **3** when it cannot write the mutation), or a
  build whose output says the *environment* failed (`no space left on device`,
  `disk quota exceeded`, `read-only file system`, `input/output error`, `too many
  open files`, on a line the toolchain wrote, not a test), is never "not a
  mutant": the sweep **stops**, names the cause, files no record, and exits **3**;
- a restore that failed (mutate exits **4**, or the file does not hold its
  original bytes afterwards) stops the sweep at once, exits **4**, and prints
  `LEFT MUTATED: <file>` for every file that no longer holds the bytes it had at
  the start;
- before each mutant, `-min-free-mb` (default 1024, 0 turns it off) refuses a file
  system, the run directory's or the temporary directory's, with less free than
  that. A platform that cannot say (Windows) is "unknown", not "full".

`HUNG` is not a theoretical category. Deleting the check that a retry policy
is honourable does not fail a suite; it makes the suite wait out an hour
somebody mistyped into the wrong field.

### A panic is not an assertion

*"The suite went red"* has two causes, and only one of them is a test. A test that
asserts fails because it compared a value with the one it expected. A test that
merely walks past the guard fails because the code after it indexed past an array,
dereferenced nil or divided by zero — a crash no author wrote an expectation for.

Twice in one day in `go-numerics/special` the only thing that made a mutated range
guard red was such a panic (`x < 512` written `x <= 512` failed only with `index
out of range`, special#71, and `x < jyFastMaxX` the same way, special#73), and a
sweep that counts any red as caught reported both as held. **A panic red is
luck**: the next change that enlarges the table makes the mutant survive,
silently. So a red suite is read once more:

```console
[5/5] caught by PANIC kn_fast.go:102  x < knFastMaxX  [< to <=]  1s  no test failed by an assertion (read from go test -json events)

5 mutations: 3 caught, 1 caught by PANIC, 0 not mutants, 1 survived, 0 hung, 0 unread

what nothing holds:
  SURVIVED         kn_fast.go:89  s <= math.MaxFloat64  [<= to <]
  caught by PANIC  kn_fast.go:102  x < knFastMaxX  [< to <=]
```

The rule: **a red suite is `caught by PANIC` when the output holds a panic, unless
some test that did not panic printed an assertion line.** And **ambiguity resolves
to PANIC**: a false alarm costs a look at one report line, a false certificate is
the strongest false reassurance this tool can give. The first versions were wrong
in both directions on real go1.27.4 output, which is why the fixtures are captured
from the go tool (`mutsweep/testdata/review`, `review3`) rather than written by
hand:

- **An assertion line** is what `t.Error`, `t.Fatal` and `t.Log` print: an indented
  `file_test.go:7: …`. **Text cannot tell `t.Log` from `t.Error`**, so the lines
  printed by a test that panicked, or by any ancestor of it (test2json files a
  subtest's panic under its *parent*), are never assertions: `t.Logf("x = %d", x)`
  and then an index panic is the commonest test there is. A panic value that
  prints like an assertion line is not one either. What a test that **passed**
  logged (`go test -v` prints it) does not count.
- **⛔ An assertion line is never the START of a panic**, whatever its message
  says. The runtime prints `panic: …` at **column 0**; `t.Error` and `t.Fatal`
  print an *indented* source position, so the line's own prefix states who printed
  it and the "ambiguity resolves to PANIC" rule has no ambiguity to resolve. This
  was a defect, not a refinement: a decline test that reports a recovered crash —
  `t.Errorf("empty: %v, want …", err)` where `err` wraps `panic: runtime error:
  …`, which is the ordinary shape of a test written to hold a nil check — tainted
  *its own* test, its assertion lines were discarded, and a guard held **by an
  assertion** was certified `caught by PANIC`. Measured on `go-pdfkit/reader`
  `signature.go:69` under v0.11.0: rewording that helper from `panic: %v` to
  `crashed (recovered): %v`, with no change to what the test asserts, turned the
  same sweep into `caught`. ⭐ A verdict that moves with the wording of a message
  is not a measurement. The control is `review3/framepanic`, whose panic *value*
  prints an assertion-looking line: its `panic:` is at column 0 on the line
  before, so it is still a panic.
- **A crash of the runtime is a panic too**, whichever words announce it:
  `fatal error: …` (a stack overflow, a map written by two goroutines, and on
  Windows a nil dereference whose exception does not fit in the goroutine's
  stack) or `PC=0x…`. No assertion speaks there either. Such a red used to be
  certified `caught`: a guard held only by a stack overflow now reports
  `caught by PANIC`.
- **A panic** is a line holding one of those words or `panic:` followed, at any distance, by the
  runtime's `goroutine N [state]:` header; a message of twenty lines, or a 100 KB
  line that test2json delivers in fragments (joined per test before matching), is
  still one. A passing test that prints `panic:` and a stack, or an assertion
  quoting one, is not: only tests not known to have passed count. This covers a
  panic in a subtest, in a goroutine the code started, and the expiry of
  `go test -timeout`. A panic that no test can be blamed for taints the package it
  killed: none of that package's lines count.
- **Nothing is attributed across packages.** Tests are keyed by package, so
  `a.TestParse`'s assertion is not hidden behind `b.TestParse/edge`'s panic.
- **Two readings, and the report says which one answered.** When the command is
  `go test` with `-json`, the events say which package and test printed each line.
  Otherwise the plain output is read, and a line belongs to the test named by the
  last `=== RUN` or `--- FAIL:` line before it, within one package. That is a
  reading of prose, so the header of every sweep names the method.
- **No evidence is not luck.** A red suite with no panic in it — a `TestMain` that
  exits 1, a vet failure — stays `caught`: the claim that a guard is held only by
  luck needs a panic to point at.
- **⛔ The verdict depends on which tests ran.** The first panic ends its test
  binary, so a test that would have asserted afterwards never runs. The same
  mutant can therefore read `caught` or `caught by PANIC` with `-shuffle`, `-run`
  or a different package order. A panic red is reported as luck because the
  assertion it needs may simply not have been reached: run the failing test alone
  to ask.
- **An assertion line counts only from a test that FAILED**, by a `fail` event or
  a `--- FAIL` line of its own, and that did not panic. A test that is merely not
  known to have passed may be one still running when the panic ended the binary,
  logging progress, and would have passed: its `t.Log` is not an assertion.
- **⛔ A `--- ` line with NO NAME is not a verdict**, and reading one as a verdict
  made a real panic read as `caught` — a guard nothing holds, reported as held.
  `--- Expected` is what every failed testify `assert.Equal` prints (testify sets
  difflib's `FromFile` to `"Expected"`, `assert/assertions.go:1965` at v1.12.1;
  difflib writes it as `--- %s`, `difflib.go:589`), and it carries no colon, so
  the name was taken from the whole line: a test called `---`, recorded as having
  **passed**, under which every later line — the panic included — was then filed.
  A verdict truncated to `--- FAIL:` did the same with the *empty* name, which is
  the key that decides whether a panic belonging to no test killed the package.
  Both now require a name, and a nameless `--- ` line leaves the current test
  unchanged: it is something a test *printed*. Found by
  `FuzzReadersKeepAVerdictAboutATest`; measured in `panic_test.go`, where the
  whole suite was green on the old code for both inputs.

#### A test that calls `recover()` is refused

`recover()` in the swept package's tests turns the panic of a deleted guard back
into an ordinary failure: the test reports it with `t.Errorf`, the run prints
`--- FAIL`, and the mutant reads as **caught by assertion** when the guard is in
truth held only by the panic. Measured on `weft-ha-postgresql` v0.7.0, which had
`recover()` in four test helpers: 12 of 12 mutants "caught"; with the `recover()`
removed (v0.7.1) the same 12 were `PANIC`. mutsweep cannot tell, from the output
of a run, a failure the test meant from one it caught on the way down, so it does
not print a verdict it cannot vouch for: it **refuses the sweep**.

- It reads, with `go/ast`, four kinds of site: a call of the builtin `recover()`;
  testify's `Panics`, `PanicsWithValue`, `PanicsWithError`, `NotPanics` (and `f`
  variants) in a file that imports testify, and gomega's `Panic`/`PanicWith`; a
  `defer`, or a `Cleanup` call, whose function **reaches** something that ends
  the goroutine or the process (`Fatal*`, `FailNow`, `Skip*`, `Goexit`, `Exit`,
  anything of testify's `require`, or a third-party function whose source is not
  read); and a fail-now method, a recovering assertion or `Cleanup` held as a
  **value** (`f := t.Fatal`, `check := assert.NotPanics`, an assertion in a
  table, `later := t.Cleanup`), because it is called later under another name. Reach is followed by name
  through the functions, methods, package variables and local bindings of the
  module (`fail := func() { t.FailNow() }; defer fail()`), not by a list of
  spellings. The kinds match by name, so they over-report; a selector the type
  checker resolves to a struct **field** (a field named `Skip`) is not a site.
- Where: every `*_test.go` of the swept files' directory **and of every package
  of the module that can reach the swept one and that the command runs**
  (internal and external `_test` packages alike, built or not, because a tag that
  is on in CI makes it live); the functions of those directories' non-test files
  that a test mentions, or that non-test code does not mention outside their own
  declaration; and every non-test file of a package **of the same module** that
  the tests import and production does not. A package of the module that the
  tests **and** production both import is read as production files are: for the
  functions a test mentions. Only a file with no build condition
  makes a package "production", makes a selector a field, hides a
  dot-imported name behind a declaration of the package, or counts as
  production using a function: the condition is asked of `go/build` for a platform that does not
  exist, so a `//go:build` line, a `_GOOS`/`_GOARCH` suffix (every one the
  toolchain knows), cgo, and a name the go command ignores (`_x.go`, `.x.go`)
  all leave the file out. A `recover()` in production code stays allowed.
- It refuses rather than guess: a `.go` file of the module that does not parse
  (test or not, any package), a `go.mod` that is not a regular file or whose
  `module` directive (line or block form) it cannot read (the file is cut into
  tokens as the go command cuts it; two `module` directives, a block left open,
  a parenthesis out of place, a `/* */` comment or a string with a backslash
  refuse), a directory that the pushed commit holds as a symbolic link, a
  submodule or a file (`-hook` reads the commit, which has nothing below it),
  a path the commit cannot answer for (`-hook` only: no `go.mod` in the
  commit at or above the directory, an imported directory of the module that the commit does not
  hold under that exact spelling, case included, or a commit with two
  directories or two `.go` files that differ by case only: a file system that
  folds case builds what the commit does not show), a `-run-in` directory
  in another module, more than 20000 files or 8 MiB per file in one directory,
  or more than 100000 files and directories or 256 MiB in all.
- A package-level `recover` never exempts a call (whether it holds depends on the
  build, which the scan cannot read; waive the rare legitimate case); a local or a
  parameter named `recover` shadows it, a method `x.recover()` is not a call.
- Refusal is exit 2, `file:line` for every site on stderr, **no** baseline, no
  mutant run, no verdict, no record filed. `-hook` runs the same scan on the
  commit it judges (`HEAD`, not the working tree) for every pushed file whose
  guards the push changed, and refuses; a push that changes only tests is not
  judged. The command must be `[env K=V...] go test ...` or `offload test
  [offload flags] ...`; any other (a shell, a Makefile) is refused because it may
  set build flags this tool cannot read. The program is the bare name `go` or
  `offload`, or the absolute path of the file that name finds on this tool's
  `PATH`: another file called `go` is a wrapper (`go.exe` is the bare name on
  Windows only), and `PATH` set through `env` is refused. `GOTOOLCHAIN` can
  make the go command run another file of the `PATH`: unless `go env
  GOTOOLCHAIN` (with the command's own variables) answers `local`, a `PATH`
  entry named `go1...` or `...-go1...` is refused, as is a `PATH` directory
  that cannot be listed; `env GOTOOLCHAIN=local go test ...` clears it. The
  host an `offload test` runs on is not checked for this. The command is read
  by an **allowlist**:
  the `go test` flags this tool knows (`-v`, `-race`, `-short`, `-failfast`,
  `-cover*`, `-count`, `-run`, `-skip`, `-timeout`, `-tags`, `-p`, `-parallel`,
  `-cpu`, `-shuffle`, `-bench*`, `-vet`, `-mod`, `-buildvcs`, `-trimpath`,
  `-fullpath`, `-msan`, `-asan`, `-modcacherw`, `-a`), in the command and in
  `GOFLAGS` (the variable itself and `go env GOFLAGS`), and the package patterns
  `.`, `./dir`, `./dir/...`. Every other flag is refused: `-overlay`, `-modfile`
  and `-C` change the sources, `-toolexec` and `-exec` the programs, `-c`, `-o`
  and `-list` whether tests run, `-json` the lines the verdict is read from;
  flags of the test binary go after `-args`. A `GO*` variable set by the command
  outside a short list (`GOMAXPROCS`, `GOGC`, `GODEBUG`, `GOOS`, `GOARCH`...) is
  refused too, `GOTRACEBACK` first: `none` removes the goroutine trace that tells
  a panic from an assertion. The sweep also sets `GOTRACEBACK=single` for the
  runs it starts, and reads a panic printed with no trace as a panic. For
  offload, forwarding `GOFLAGS` is refused, and the remote GOFLAGS is pinned
  empty by offload's agent. The scan refuses a `.go` name that is not a regular
  file.
- The waiver is a comment **on the same line as the site** (physical line,
  `//line` directives are ignored): `// mutsweep:recover-ok <reason>`. The reason
  is required (a bare `mutsweep:recover-ok` waives nothing), `/* */` is not read,
  and a waiver on a line of a test or helper package with no site is itself
  refused, so a waiver cannot outlive the call it excused. There is no environment
  variable and no flag that skips the check.
- **Not seen**: a helper outside the module (`replace` and workspace directives
  are not followed), a function of a package production also imports that no
  test names, a function value
  received as a parameter, held in a struct field or behind an interface, a
  method of a type declared outside the module, a test that re-executes its own
  binary, cgo, the files of the remote host of `offload test`, or a site added to
  the tests after a sweep: a record is keyed by the guarded file's bytes alone
  (see `-hook`). This is a lint: a verdict no test could erase would need the
  mutant to leave a marker, which mutsweep does not instrument.

#### Known false alarms (safe direction)

Each of these reads `caught by PANIC` when a real assertion exists. They are kept,
because telling them apart would take parsing the frames of the output, and a
false alarm costs a look at one line where a false certificate costs the whole
point of the tool. A PANIC from plain output carries the note *re-run with
`go test -json` to confirm*.

- **A real assertion hidden behind a subtest panic** (`nilmap`): the subtest
  asserts, then the parent panics, and plain, `-v` and `-json -v` file the parent's
  panic under the subtest that ran last.
- **A parallel test that asserted but was still running** (`parallel`): the panic
  ends the binary before it reports its own failure, so nothing says it failed.
- **A test that asserts and then panics in the same test** (`assertthenpanic`):
  its lines cannot be told from `t.Log`.
- **A failing `Example` next to a panic in another package**: an Example's failure
  is a `got:`/`want:` block, not a `file.go:N:` line.
- **`b.Fatal` next to a panicking benchmark**, in plain output.
- **A stack dump printed by a passing test**, in plain output without `-v`, where
  nothing says which test printed it (`stackdump`).

This needs the `mutate` that comes with it: `mutsweep` asks it to print a caught
mutant's output (`mutate -echo`). An older one rejects the flag with exit status 2,
which is also how it says "did not compile", so every mutant would read as "not a
mutant" and a gate that ran nothing would pass. `mutsweep` therefore asks `mutate`
whether it knows `-echo` before the baseline and **refuses with exit 2**; a
`mutate` that slips past the check is `NOT RUN`, which fails the gate. Only
mutate's *own* refusal counts (exit 2, and its output *begins* with the flag
error): a CLI under test whose flag tests print the same phrase does not turn a
survivor into `NOT RUN`.

### Init-clause refusals, and a deletion that does not compile

`if v, err := f(); err != nil { return … }` is a refusal like any other, and
`mutsweep` lists it. It used to be skipped: not swept, not counted, not
reported, so a sweep read as clean beside a guard whose test passed with the
guard neutralised. Deleting such an `if` would also delete the statement in its
Init clause, so it is mutated differently: the condition `C` becomes
`false && (C)`. The Init statement and every use of its variables stay, and the
body is unreachable.

The same mutation is the **fallback** for an ordinary refusal whose deletion
does not compile (a variable used only in the condition is left unused: 8 of 11
refusals in one file read "not a mutant" that way, which means a guard nothing
tests). `mutsweep` retries it as `false && (C)` and reports the verdict of that
run, with a note saying so. "not a mutant" is now only for a guard where neither
mutation compiles. `-mutate boundary` visits the conditions of init-clause
`if`s too.

### A refusal with an `else`, and the `else if` nobody listed

⛔⛔ An `if` that **had an `else` branch was excluded outright**, and so was every
`else if`: not swept, not counted, not reported, so a package of `if`/`else`
guards read as a **clean sweep** about a shape the walk never looked at. Two
different reasons, one symptom — the exclusion was explicit for the first, and
an `else if` is simply **not an element of any statement list**: it lives in the
`Else` field of the `if` before it, so a walk over statement lists reaches its
*body* and never its *condition*.

Measured at **v0.13.0** against a control file of five shapes, now
`TestCollectSeesAnIfThatHasAnElseBranch`:

| shape | v0.13.0 | now |
|---|---|---|
| `if x > 0 { … }` | listed | listed |
| `if v, ok := m[k]; ok { … }` | listed | listed |
| `if x > 10 { … } else if x > 5 { … }` | **neither condition** | both |
| `if x > 3 { … } else { … }` | **nothing** | listed |
| the same two branches with no `else` | listed | listed |

⭐ The last two rows are the **control**: the same condition, the same two
branches, differing only by the `else`, and only one of them was swept. Without
that pair, *"an `if` with an `else` is skipped"* and *"an `else if` condition is
skipped"* are two readings of one symptom — and the first account of this
finding named neither, blaming the init clause that the section above had
already fixed.

**Deletion is the wrong mutation here**, which is most likely why the exclusion
was written: deleting `if C { A } else { B }` removes *both* arms, which is "the
decision removed" rather than "the guard removed", and a suite would go red for
a reason that says nothing about `C`. So the mutation is the one the section
above already provides — the condition becomes `false && (C)`, every arm stays
compilable, and the `else` arm runs unconditionally. Nothing new was needed but
the removal of a skip.

⛔ A refusal is mutated that way when it has an Init clause, **or** an `else`,
**or is itself somebody's `else`** — and the third is not implied by the other
two. The **last** link of a chain (`} else if x > 5 { return 1 }`) has neither an
Init nor an `else` of its own, and deleting its bytes leaves a dangling
`} else` that does not compile. What disqualifies deletion is being an `else`,
not having one.

⚠ What this is worth, stated rather than inflated: on `go-fleettools/fleettools`
it moved `cmd/recur` from **61 refusals to 62** and left `cmd/gotest` (16),
`internal/cli` (13) and `internal/fleet` unchanged, and this repository's own
`mutsweep` package stayed at **104** — a codebase that returns early instead of
writing `else` has few of these. The gain is not a count: it is that a sweep no
longer reports *clean* about a shape it never looked at.

⛔ And the gate caught the author of the gate. Extracting the per-`if` collection
into its own function made its two **rejection** sentences *changed* refusals, so
`mutsweep -hook` demanded a sweep of them — and **both SURVIVED**: nothing in the
suite had an `if` with a long body, and nothing had one that does not end in a
`return`, so *"a refusal is a **short** body ending in a **return**"*, the
definition this whole tool rests on, was asserted **nowhere**.
`TestWhatIsNotARefusal` states it now, with the bound inclusive on both sides —
three statements listed, four not — because *"long bodies are excluded"* is not a
bound.

⛔⛔ One of those two **could not be held by any assertion as it was written**:

```go
if len(ifs.Body.List) == 0 || len(ifs.Body.List) > 3 { return nil }
if _, isReturn := ifs.Body.List[len(ifs.Body.List)-1].(*ast.ReturnStmt); !isReturn { … }
```

Delete the first line and the second indexes `-1`, so the suite goes red with a
**panic** — and a panic red is the verdict this tool prints *beside the
survivors*, because the line doing the catching is the one below, and the next
change that reorders the two makes the same mutant survive in silence. The
emptiness is now refused by the return test itself (a `nil` last statement is not
a `*ast.ReturnStmt`), which leaves two bounds a test can state. ⭐ **A guard whose
removal panics is a guard no test holds** — write it so the removal fails an
assertion, which here cost one local variable and no behaviour at all.

### Boundaries: `-mutate boundary`

Deleting a refusal is the wrong mutation for a range guard. The defects found in
`special` were all **boundary** ones, and deleting `if x < 512 { return … }`
fails a suite for a quite different reason than moving it one step does.

```console
$ mutsweep -mutate boundary -files kn_fast.go -- go test -json ./...
```

For each comparison in a refusal's condition, and in a `for` loop's, it tries the
other side of the edge: `<` to `<=`, `<=` to `<`, `>` to `>=`, `>=` to `>`. A
condition with two comparisons gives two mutations; `==` and `!=` are not
boundaries. Deletion stays the default (`-mutate delete`).

Each mutation is addressed exactly as a deletion is: the text up to and including
the operator, widened with preceding source until it occurs once in the file, so
two identical `if n < 3` in one file are two mutations rather than one ambiguity.
A target for `-only` is the line of the operator, as the report prints it, and
names every mutation on that line.

The command that `mutsweep` drives is now `-mutate-bin` (it was `-mutate`, which
is the kind of mutation). Nothing else about the report changes: the same five
verdicts, the same baseline before anything is mutated.

### Sites a refusal walk never reaches: `-sites all`

A refusal is an `if` whose body ends in a `return`, or a `case` / `default`
clause of an expression switch that does (a short body with no control flow of its
own; a `default` is keyed by the negation of the other clauses, and a clause a
`fallthrough` reaches is a guard like any other; a type switch or a select has no
refusals). A clause is deleted, or, when that does not compile, disabled: its
values become `false && (C)` in a tagless switch, and its body is made unreachable
and followed by a return of the zero value of every result in a tagged one or a
`default`. A `default` that already returns the zero value of every result, and
ends the function, cannot be deleted (no return) and zeros would be the code
itself: it returns a non-zero value of each result instead (`1 == 1`, a non-empty
string, `1`, a non-nil `error`, `make(T, 1)` for a slice, a one-entry map, the
first basic field of a struct, the first element of an array, a new pointer), which
a test that reaches the default and asserts its result turns red. What counts as a
zero is read through the type checker over the whole package (the non-test files of
its directory, as they are in the working tree), not from its spelling: a named
constant, a `0` or `""` of a named type, an empty composite literal, all are zeros,
and a local that shadows a type or `true` changes nothing. A `nil` result of an
interface that is neither empty nor `error` takes the value another clause of the
same switch returns, when that value uses nothing declared inside that clause. When
the package does not type-check, the spelling decides, and a zero the spelling
hides can then survive as an equivalent mutant (it is never reported as caught);
imported packages are not resolved. A change on any line of a switch, from its tag
to its closing brace, is a change to its `default`: the push gate asks that default
to be swept too.

A guard that no mutation can be compiled for is **NOT JUDGED**: the sweep exits 1
and the push gate refuses it, as it does a survivor, because nothing says whether a
test holds it. It is the case of a terminating `default` returning zeros of a type
with no spellable non-zero value (`nil` of a function, a channel, a pointer to an
imported type, a struct with no basic field, an interface with methods when no other
clause gives a value): move that return after the switch, so that deleting
the clause compiles. Three shapes of guard are
outside that, and a lane that says "every guard" over a refusal walk gates only
some of them (go-numerics/special#75):

```console
$ mutsweep -sites all -files jn_yn_fast.go -- go test ./...
```

| kind in the report | site | mutation |
|---|---|---|
| `[loop]` | an `if` whose body ends in `continue` or `break` (a loop that skips an element refuses it) | deleted, or `false && (C)` when that does not compile |
| `[branch]` | any other `if`: it assigns, or its body is long | the condition becomes `false && (C)` (deleting would remove a decision, not a guard) |
| `[return=true]`, `[return=false]` | a boolean return expression: a comparison, `&&`, `\|\|`, a negation | the expression becomes `true`, then `false` |

With `-mutate boundary` the comparisons of `[loop]`, `[branch]` and `[return]`
sites are moved too. Each site is addressed by its own text, widened until unique,
so the second of two identical comparisons is a site of its own.

**It is off by default**, and that is a decision, not an omission: the push gate
and every record count the default walk, so widening it would make every record
on the machine stale at once. `-tally` prints what the default leaves out
(`not swept (add -sites all): 2 [branch], 2 [loop], 6 [return=true] ...`), so a
"covers every guard" claim can be checked against it. A line `-only` names that is
such a site is no longer called "not there": the error says it is a `[loop]` site
that `-sites all` visits. A sweep with `-sites all` files its record like any
other, and an `-only` run counts the walk it visits, so a full record made by an
older mutsweep is repaired the same way (#30).

### The taxonomy is not invented here

PIT, the mutation testing tool for Java, has reported these outcomes for years,
and four of them are four of the five above under other names
([pitest.org, *Basic concepts*](https://pitest.org/quickstart/basic_concepts)):

| PIT | here | PIT's definition |
| --- | --- | --- |
| Killed | caught | "A test caught the mutation successfully." |
| Killed | caught by PANIC | none of PIT's outcomes in this table separates it: it is a refinement of Killed, for a kill that no test's assertion made |
| Survived | SURVIVED | "The mutation was not detected by the covering test." |
| Timed Out | HUNG | "A mutation may time out if it causes an infinite loop, such as removing the increment from a counter in a for loop." |
| Non viable | not a mutant | "could not be loaded by the JVM as the bytecode was in some way invalid" |
| Run error | NOT RUN | "something went wrong when trying to test the mutation" |

Arriving at the same five independently is some evidence they are the joints of
the thing rather than this tool's habits. PIT has two more that this does not:
**No coverage**, which it can report because it knows which tests cover each
line, and **Memory error**. Neither is available here, and a sweep that cannot
tell "no test covers this line" from "the tests covered it and said nothing"
should not pretend otherwise — in Go both arrive as a green suite.

Whether PIT counts a timed-out mutant as killed in its score, that page does not
say. Here it is kept apart deliberately: a suite that notices only by failing to
return names no cause, costs a runner its whole budget, and on a loaded machine
is indistinguishable from slowness.

### What it refuses to do

**Run inside another sweep.** A sweep runs a command of somebody's choosing,
and if that command reaches this tool again, each mutant starts a sweep of
its own. That is not hypothetical: a configuration with no run directory
once made the command run in the tool's own directory, where `go test ./...`
is the tool's own suite — **10,837 processes and a load average of 532**
before it was noticed. The refusal travels in the environment, because the
recursion is about the *command*, not about a directory.

**Start in a tree holding a stale temp file.** Restoring a mutated file writes
a `.<name>.atomicwrite-<n>` temp file beside it and renames it over the
original. A sweep killed between the two leaves that file in your tree, where
`git add -A` commits it (go-fde/veracrypt v0.8.0 shipped one). A sweep now
looks under `-dir` and `-run-in` (not `.git`) before touching anything, names
every such file and exits 2; delete them and run again.

**Report a guard it could not address.** Two guards in one file often have
identical text, and `mutate` rightly refuses an ambiguous replacement. Each
deletion is widened with preceding source until it occurs exactly once —
without which those guards read as "not a mutant", and a sweep validated
against a known answer showed it had been dropping real survivors in
silence.

**Pass a sweep that found nothing.** A changed predicate, a wrong directory
and a build tag that excludes everything all arrive at "no refusal found",
and all of them read as success unless that is an error.

### A survivor is not yet a defect

Of 66 survivors across those five runs, 57 were not defects: a bound doubled
one layer down, a fast path whose general path gives the same answer, a
short-circuit that only saves work. Read each one — and read the **end** of
the function, since most of them are held by something further in. The
summary says so where somebody will see it.

### Every survivor is triaged: what does the guard cost?

A survivor is not an invitation to delete the guard. For each one, `mutsweep`
builds the package's test binary twice (original, mutant) and runs every test
alone, three times, reading `runtime.MemStats` `Mallocs` and `TotalAlloc`
around it (the baseline of an empty selection is subtracted):

    triage: NOT equivalent: allocs differ in TestNamesOfNothingIsEmpty (allocs 89 → 90 [+1], bytes 8576 → 8592 [+16]) — the guard has an observable cost: assert it with testing.AllocsPerRun in that test; ...
    triage: no difference measured by per-test heap allocations (...). That is all it measured: system calls, time, and the state a test never reads back ...

A difference is a test you can write with `testing.AllocsPerRun`. No
difference is **not** a proof: it only says what was measured, and names other
observables (system calls, the state after the call, an error returned, a
seam). The word "equivalent" is never used without "NOT". The triage is kept in
the record, and the `-hook` refusal prints it and says that removing the
guarded code to quiet the gate is refused practice. There is no waiver. A
package with its own `TestMain` is reported as "triage not run".

The triage builds the package's tests with the sweep command's build tags: the
`-tags` of a `go test` command, or `-tags a,b` of mutsweep itself when the
command has no `-tags` flag of its own (the last one in the command is read,
in either spelling). A
wrapper that passes a tag itself (`go run ./internal/testboth`) is refused
before the sweep starts, like every command that is not `go test` or
`offload test`. A test
behind a tag is invisible to a build without it; with no test under the tags
tried, the line says "triage not run: ... has no test under <the tags tried>".

### A sweep leaves a record, and `-hook` refuses a push no sweep covered

A sweep used to leave nothing but its report, which made this an **analysis
tool, not a gate**: nothing failed when it was not run. That was measured, not
argued. Over 2026-11-18/19 two sessions wrote "break-checked" over hand-made
mutations while `mutsweep` sat installed, and when it was finally run it found
three refusals no test held — all in code **already merged**.

So a delete-mode sweep now files a **record** per file it swept completely,
keyed by the SHA-256 of the file's bytes, under the user config directory
(`MUTSWEEP_RECORDS` overrides it). And:

    mutsweep -hook        # a Claude Code PreToolUse hook on Bash

reads the hook payload and, when the command pushes with `gitpush`, refuses the
push if it sends a non-test Go file holding refusals that:

| | |
|---|---|
| have **no record at the bytes committed at HEAD** | refused: never swept as it is now |
| have a record with **SURVIVED** or **HUNG** | refused, naming the line |
| were swept by an older walk that found **fewer** refusals | refused |
| have only **caught by PANIC** | allowed, and said |

Editing a file changes its key, so a record cannot vouch for bytes it never
saw — a comment included. The loop the report recommends clears it: write the
test a survivor asks for, re-ask just that line with `-only file.go:line`, and
the `-only` run **updates** the record for those bytes without re-sweeping the
file.

⚠ **caught by PANIC is not refused**, deliberately. For an *indexing* guard —
one whose deletion makes the next line index out of range — a panic is the only
red any test can produce, so refusing it would make the gate impassable for
correct code. A gate that must always be waived teaches waiving.

⚠ **What it does not see**, said rather than implied:

* it judges **HEAD**, so `gitpush origin other-branch` from another checkout is
  judged by the wrong commit;
* it does not see `ghmerge`, which merges by number with no tree here to hash —
  a branch merged that way was pushed, and the push is where it was judged;
* a record is keyed by the guarded file only, so **deleting the test** that held
  a guard does not invalidate the record — keying on every `_test.go` would
  invalidate every record on every test edit, and a gate re-sweeping for a typo
  in an unrelated test gets waived by habit;
* it reads the command's text, not a shell. A line that names `gitpush` through a
  form the reader does not parse (`brief -n 60 -- gitpush …`, `env X=1 gitpush`,
  `bash -c 'gitpush …'`, `GITPUSH`, `git""push`, `git$''push`) is caught by a
  **floor**: the segment is judged as a push, in the directory and after the
  `git commit` the reader had reached at that segment, and `MUTSWEEP_SKIP` does
  not waive it. The floor refuses on every judge error a plain push is refused on
  (a shallow clone, an unreachable or stale origin, a remote not named `origin`,
  unrelated histories, several push URLs). **The directory is a whitelist:** the
  reader follows a line only through `cd <literal path>` to a directory that
  exists now, and simple commands whose first word is one it knows (`git`, `go`,
  `gotest`, `ls`, `grep`, `echo`, …) with no assignment, no unbalanced quote, no
  `$` `` ` `` `(` `)` `{` `}` and no `-C`, `--git-dir`, `--work-tree`, `--chdir`,
  `--cwd`, `--directory` word. **A floor push is passable only when the
  segment's program IS `gitpush`:** the segment's first word, once runner
  wrappers are stripped, must be `gitpush` itself. Any other segment that
  mentions the word (`git -c alias.p='!cd r && gitpush o x' p`,
  `git submodule foreach`, `rebase --exec`, `bisect run`, `difftool -x`,
  `make --dir=r push-gitpush`, `xargs gitpush`) may run it in a directory the
  hook cannot know, so its directory is **unknown** and it is **refused**. A
  list of directory options cannot hold (GNU `make` accepts abbreviated
  options), hence a whitelist. **Accepted cost:** `echo gitpush` and
  `grep gitpush f` are refused too, in a repository where a push would be
  refused. **The place is followed only on a line the reader fully lexes.** A
  `cd` is followed, and a directory other than the hook's own trusted, only
  when EVERY token of the WHOLE line is in the subset it lexes: plain words,
  terminated quotes, the modelled operators (`;` `&&` `||` `|` `&`, newline)
  and the modelled first words. Anything else anywhere in the line (a comment
  `#`, a here-document or here-string `<<` `<<<`, `$(`, a backtick, `<(` `>(`,
  `(` `)`, a `{` or `}` group, `;;`, a non-empty `$'…'`, an unterminated quote,
  a control byte other than tab and newline, a non-ASCII byte outside quotes)
  makes the directory unknown, and the push is refused. The reader splits
  words on space and tab only (like a shell), never on `\r`, `\v`, `\f`,
  U+0085 or U+00A0, which a shell takes as letters of a word. A `time` is
  followed only when NO option or `--` comes after it (`time -p cd W` is not
  followed: zsh runs `-p` as a command). A backslash-newline is a continuation
  only when the backslash is not itself escaped and not inside single quotes
  (`echo x\\` then a newline is a real line break). **Accepted cost:** a
  plain push on such a line is refused too (`gitpush o x # note`), where it
  would be refused. **Runner wrappers are transparent** (`brief`,
  `time`, `nice`, `nohup`, `timeout`, with their options and `--`): the wrapper
  is stripped and the program behind it must itself be `gitpush`, so
  `brief -- find r -execdir gitpush …` and `timeout 60 make --directory=r …` are
  floor pushes in an unknown directory. `time` is a shell keyword, so
  `time cd W` **is** a `cd`; behind any other wrapper a `cd` moves nothing and is
  not followed. Anything else (a subshell or group, `pushd`, `env`, `GIT_DIR=…`,
  `bash -c`, a `cd` to what an earlier segment creates) makes the directory
  **unknown**. The same holds for a **plain** `gitpush` that follows such a line
  (`(cd W && gitpush o x)`, `pushd W && gitpush o x`) or carries a `GIT_*`
  assignment: it is **refused** as unknown, never judged from the starting
  directory. Lines are cut at `;`, newline, `&&`, `||`, `|`, `|&` and a single
  `&` **outside quotes** (not the `&` of `2>&1`, `>&2`, `&>f`), so
  `sh -c 'cd W && gitpush o x'` is one segment, not two. **A `cd` is followed
  only when it runs unconditionally in the current shell:** not the right side
  of `&&` or `||` (it may not run), not in a pipeline, not next to a `&`
  (`true || cd W; gitpush o x`, `cd W | true; gitpush o x`,
  `true & cd W && gitpush o x`); otherwise the directory is unknown and the
  line is refused. A floor push in an
  unknown directory is **refused**, and its message names the directory it
  judged, not the hook's cwd. The floor passes unjudged
  only on **proof** that the directory is no repository: `git rev-parse` exits
  128 with "not a git repository", and the hook's own environment sets no
  `GIT_DIR`, `GIT_WORK_TREE`, `GIT_CEILING_DIRECTORIES` or
  `GIT_DISCOVERY_ACROSS_FILESYSTEM`; dubious ownership, an unreadable directory
  or a missing git are not proof. **Accepted false reds:** any floor segment
  that is not `gitpush` itself (`env X=1 gitpush`, a subshell), and a segment
  that merely names the word (`grep gitpush f`, `echo gitpush`, a branch called
  `gitpush-x`) in a repository with a removed guard or no `origin`.
  **Not closed by text matching, and allowed:** `${E}` and `$(…)` expansions,
  variables, globs, aliases, symlinks, scripts that call `gitpush`, and a plain
  `git push`.

**When it cannot read a payload** — one it cannot parse, so there is no push to
name — it **allows, and says so** to the user through the hook's `systemMessage`.
An allowance that is not announced would be the gate-that-does-nothing again.
**When it sees a push but cannot find a base for it** — no remote to read, a
remote that is not configured, a line whose destination it does not model (see
below) — it **refuses, as unread**.

**The base is read from the remote, fresh.** What a push adds is judged against
the merge base of `HEAD` with the commit the default branch (`HEAD`) of the remote
the push GOES TO is at *now* (the remote word of the `gitpush` line; with none,
git's own choice: `branch.<b>.pushRemote`, `remote.pushDefault`, `branch.<b>.remote`,
then `origin`), read with `git ls-remote` at the URL **git itself** gives for a
push (`git remote get-url --push`: `pushurl`, then `url`, with `insteadOf` /
`pushInsteadOf`), not with the local `origin/HEAD`, and never from `origin` when
the push goes to a fork. The line is read only where it can be read the way git
reads it: a plain option (`-u`, `-f`, `--force-with-lease`, `--no-verify`,
`--tags`, bundles of those) is passed; an option that takes a value as a word
(`-o`, `--push-option`, `--receive-pack`, `--exec`, `--recurse-submodules <x>`),
`--` and any option the gate does not model are **refused**. `--repo <r>` /
`--repo=<r>` name the remote and are read; a line naming both `--repo` and a
positional remote is **refused**, as is a
URL where a configured remote is expected and a remote with several push URLs.
The local ref is only the memory of the last fetch: a branch rebuilt on a newer main has a
merge base with that memory that is older than its true one, and the commits main
already holds would be charged to the push. When the base cannot be established
the push is **refused as unread** (never guessed, never allowed): the remote cannot
be read (unreachable, empty, no `origin`); its tip is not in this clone (the
refusal says `git fetch <remote>`); the clone is shallow (`git fetch --unshallow`);
`HEAD` shares no history with the tip; or `HEAD` and the tip have several merge
bases (a criss-cross history, where git would silently pick one and a guard main
added and the branch deleted could go unseen): merge or rebase onto the tip.

**The waiver** is `MUTSWEEP_SKIP=1 gitpush …`, and it is printed to the user with
the files that went out unswept. A waiver is made in public or not at all.

### `-hook` also refuses a push that DELETES a refusal

The gate judges the refusals a push *has*. It could not see one the push no
longer has: delete the guard and there is nothing left to sweep, so the survivor
that would have refused the push disappears with it. That was the 5th, 7th and
10th recurrence of the standing rule (a guard stripped, a tool deleted, to quiet
this very gate), so the deletion has a gate of its own.

For each non-test Go file the push modifies or deletes, the refusals of the
**base** (the merge base with the remote's default branch) are compared with the
pushed tree, **by function and condition text, never by line number**. A refusal
is not gone when

* the same function still has a refusal with that condition (moved, reformatted),
* a function it calls, transitively, within the package at HEAD, has one (moved
  into a helper: the restructure the refusal recommends), or
* its condition was **edited in place** (`n < 0` made `n < 1`): the function
  still has as many refusals of its own, and the edited line is what the sweep
  judges anyway.

A refusal the branch itself wrote is in no base, so every sweep also files what it
asked about in a ledger of the repository, and the push is judged against that
too. There a refusal is identified **by its content in its function**: its
normalised condition and the tokens of its body, in the file and the function
that hold it. The line, the name of the branch and the commit the sweep ran at
are no part of it.

* An entry **counts** only while a tree the push held has, in one function, more
  copies of that content than the base has there. The trees are those of the
  commits of base..HEAD, and of the commits this branch was at, by its reflog,
  that an amend, a reset or a rebase took out of the push. Which refs reach such
  a commit is never asked: a backup branch, a tag or a stash hides nothing. A
  draft no commit held and a guard of another unmerged branch of the same clone
  remove nothing.
* Each of those commits, still in the push or taken out of it, is read **over
  what it started from**: a copy the default branch held in that function at
  that commit, or in a later commit up to the base, is not the branch's. So a
  guard the default branch moved or edited after a branch commit was made, and
  which the branch then merged, is no removal of the branch. A copy the branch
  added beyond the default branch's is still its own.
* A content that counts is **gone** from its function when the head holds fewer
  copies of it there than the push held at its most. A copy elsewhere does not
  stand for it: not in another function, not in a file the build leaves out
  (`//go:build ignore`, a foreign `_GOOS` suffix, a tag nobody sets), not in a
  file built on fewer platforms. A function that moves whole, under another name
  or into another file built at least where the old one was, keeps its guards.
* It is **answered** only by a guard the head gained since, with the same
  condition or the same body, that a sweep of the head's own bytes holds (a body
  extended, a condition tightened, and swept again), or, when the push edited a
  guard of the base and took the edit back, by that base guard. Anything else is
  `refusal removed`.
* A guard the default branch **never held** is judged by its sweep: it is no
  removal when every copy of it, in **every version** the push held, was
  **caught**, each on its own, in those very bytes, and either its function is
  gone from the head or a sweep of the head's own bytes holds every guard the
  function still has and one of them, plainly **caught** (caught by PANIC is not
  enough), replaces it: a guard that was in none of the trees that held the
  removed one, and that is built on every platform any of those versions was
  built on. Where a file is built is read from its name and its text as the go
  command reads them, and a file that imports `"C"` is built with cgo only. Which
  builds a custom tag (`-tags foo`, `amd64.v1`, a Go version)
  leaves out is not in the text: a guard under such a tag replaces only one whose
  file had the same build lines and the same platform in its name, and only a
  guard built on every platform replaces one that was under such a tag. One such
  guard may replace
  several removed ones: two guards merged into one are no removal. No verdict,
  any other verdict, or a guard deleted from a surviving function with nothing
  in its place keeps it removed; when the head's guards are swept, the refusal
  says which is missing, the new guard, a platform it is not built on, or a
  sweep that plainly caught it. A `caught` recorded under an exit status a
  runner uses for something else (64-78, or 126 and above), or by a newer
  mutsweep, counts as no verdict.
* **Which bytes to sweep.** A guard only counts here once some sweep has asked
  about it, in any bytes; one no sweep ever saw is not in the ledger.
  * The draft guard is judged by a sweep of its file as it stood in **every**
    commit of the push that held it and that the head has lost it from, those an
    amend or a rebase dropped included: one version that survived, hung or was
    never swept keeps it removed, whatever the others say. The refusal names the
    commits still to sweep. One sweep answers for every commit where the file's
    tokens are the same (white space aside, comments included), the head among
    them. Otherwise check the commit out and sweep it there; any working tree of
    the clone will do, detached or on a branch.
  * A ledger entry written by an earlier mutsweep carries no sum of those
    tokens, so it is no verdict: sweep those drafts again with this version.
  * The replacement is judged by a sweep of the head's own bytes.
  * It answers under the name of the function that holds it. Where that
    function was renamed, given to another receiver or moved to another package
    since a draft that held the guard, the name it left must be gone as well, as
    the next item asks: a call left on it reaches a function that gained nothing
    (`k.go still names One`). A function moved to another file of its package
    left no name.
  * What a function holds is told by function, the literals written in it
    included: a guard lost in one `RunE` of a function and gained in another of
    the same function is replaced.
  * A guard in a function literal at **package level** (`var One = func…`, a table
    of commands) is never excused, neither as replaced nor as gone. Those literals
    are all filed under the file's `(package level)`, so nothing says which of them
    a new guard is in, nor what name to look for once it is gone. Give the function
    a name (`func one…`, `var One = one`) before it holds a guard you may still
    change.
  * Nor is one in an **`init`**, or in a function or method named `_`: a file may
    hold several, all under one name, and nothing says which of them lost the
    guard. Give the function a name and call it from `init`.
  * A function is known by its **name**: its package, its file (or the one it moved
    to), its receiver and its identifier. That is how the gate knows a function
    everywhere, a published guard's included. It says that the function of that
    name holds a guard some sweep caught. It does not say who calls that function,
    nor whether its code was written there or came from another: who calls what is
    for the review to read.
  * One precaution is added for a draft guard, and it does not establish which
    function is which. When the head has a function that neither the draft's tree
    nor the base had, the lost guard stays removed unless the callers were left as
    they were: every declaration outside tests that named the function is in the
    head with the same text, comments aside, in the same package and the same
    builds (its file may have changed), and there is at least one. The refusal
    names the function it `may live on as`. A new declaration of the same name
    elsewhere keeps the guard removed too, unless it is the same function for the
    builds the first is not in. This refuses some honest work: a guard edited in
    `main`, or in an exported function nothing in the module calls, in a push that
    also adds a helper. Callers sent to a function that already existed are not
    noticed.
* A function is **gone** only when nothing in the head could be it, or be
  reached by its name. A moved or renamed function has not disappeared, so the
  head must hold no function of the same name (any file, any receiver), no other
  package-level declaration of that name (`var One = two`, a type, a constant),
  and no function, or variable holding a function literal, that neither the
  draft's tree nor the base had, `init` included. A new declaration in a
  `_test.go` file does not count either when the lost function was not in one.
  * Its **name** must be gone too. A call left behind may now reach another
    function (a dot import, a method promoted from an embedded type), so a file
    this push changed that still names it, comments aside, keeps the guard
    removed (`m.go still names One`).
  * A lost **method** can also be reached now as another type's, though nothing
    names it. The guard stays removed when, in the head:
    * its receiver, or the type the draft made the receiver an alias of, takes
      methods from elsewhere: an embedded type, an alias
      (`T of t.go may take One from another type`);
    * a type that had the method in the draft, because it embeds the receiver
      directly or through other types, or is another name for it, embeds it beside
      another type (`w.go embeds T beside another type that may give One`);
    * a type takes methods from a type it did not take them from in the draft, or
      on a platform it was not built on then
      (`W of w.go may now take One from X`). One the base has just so counts only
      when it had the method in the draft, or is a struct written in place, which
      has no name to tell that by. One in a `_test.go` file never counts. A
      package may be called otherwise than its path, so for a type of an import
      without a name, a change to any such import of the file counts. A type
      declared in a function, or a struct written in place, is told by the whole
      declaration around it: any change there but to comments and layout counts;
    * a type takes methods from a name that the package declared in the draft and
      declares no more, or on fewer platforms: the name is then the predeclared
      `error`, or an exported one of a package the file imports with a dot. The
      type counts though it is written as it was, and as the base has it.

    Whether the other type does have such a method is not looked up: any may but
    the basic ones (`error` may for `Error` alone), and those of another package
    when the method is not exported.
  * A file the push left alone counts for a name it holds only when the base
    already named the function in that directory. A file that shares no platform
    with the lost function never counts; those platforms are read from the file
    that held it in the draft's own tree, whatever name it had then.
  * Not looked at: what another module calls or declares; a value of another type
    in the place of one that had the method, whether where it is used
    (`var _ sub.Oner = T{}` made `sub.U{}`) or where a variable, a field or a
    result is declared (`o T` made `o sub.U`), and then a caller that did not
    change calls other code; another type argument, of a function
    (`sub.Do[T]()` made `sub.Do[sub.U]()`) or of a type, embedded or not
    (`q.G[T]` made `q.G[sub.U]`), whose generic code then calls it; two packages
    that trade the names in their `package` clauses under imports that give none;
    and a value of a type whose name the package declares no more: where a dot
    import gives that name another type, `X{}` or `X{}.One(nil)` in a file that did
    not change is of that other type. Only the types that take methods from `X` are
    looked at.
  A declaration the head builds on more platforms than the draft's tree did (a
  build line or a file name suffix gone or widened) is new on those, and counts.
  Which builds a custom tag (`-tags foo`) adds is not in the text: a declaration
  counts as new as soon as the build lines of its file changed, or the platform in
  the file's name, when the lines of the draft or of the head hold such a tag, and
  a name declared under such lines is declared no more unless the head declares it
  under the same ones and the same platform in the file's name. A file name is
  read as the go command reads it: up to its first dot, without a last `_test`.
  A file or build constraint that cannot be read or parsed is not an absence. The price is
  accepted, and fails closed: a push that deletes such a function and also adds
  any unrelated production function is refused, and the refusal names the
  candidates (`the function may live on as ...`).
* A guard **moved into a helper** is such a gained guard: it answers once the
  helper's file is swept as committed, and not before. Until then the refusal
  names it and the sweep it lacks, instead of calling it a changed return value:

      refusal removed  arm64/rng.go:rndrWord  if ok  (a guard of this condition is at arm64/rng.go:retryRNDR, line 30, which no sweep of arm64/rng.go as committed holds)
        mutsweep -dir arm64 -only rng.go:30 -- <a command that exercises it>

  Naming it credits nothing: a sweep of other bytes, of another line, or one the
  guard survived leaves the push refused. A reworded message (a `panic` text, an
  error string) is not a changed outcome; a different returned value is.
* A guard whose **body was edited in place**, same condition, new body, is not a
  removal when the head body still does everything the base body did and only
  adds conditions around it: its last statement (the `return`, `panic` or call
  that ends it) is the same text, and every other statement of the base body is
  still there, as many times, in place or inside an `if` the push inserted (not
  in an `else`, a loop or an `if` the base already had). A guard **kept** with
  its unconditional `return` turned into conditional ones is not a removal
  either, but by its own check, without this body comparison. Either way, a
  sweep of the
  head's own bytes must hold **every inserted condition by an assertion** (and,
  for a body edited in place, the guard line too): a condition caught only by a panic, a survivor, a
  hang, a stale record or a file never swept leaves the push refused, and so
  does a source that cannot be read. This accepts a conditional weakening by
  design: `if !ok { if verbose { err = nil }; return err }` keeps the refusal
  except when `verbose` holds, and passes once a test asserts what `verbose`
  changes. What the gate proves is that the new path is tested, not that it is
  wanted; that is the reviewer's question.
* A guard **kept** whose refusal returns **another error** (a `%w` added for a
  sentinel) is not a removal either, when the head still has exactly one guard of
  that condition, a refusal ending in a `return`, and a sweep of the head's own
  bytes holds the guard line by an assertion. Only what is listed here may
  change: a result of that `return` which is, before and after, a call of
  `fmt.Errorf` or `errors.New` (as the file imports them), the new call taking
  literals, names or selectors, and keeping every other argument of the old one
  once, in order (in a function with a `defer`, which could recover its panic, a
  selector counts as such an argument). Everything else in the function is token
  for token the same, and it names no result. Any other changed
  result, statement or surrounding condition stays refused, as do a catch by panic
  only, a hang, and a stale or missing record. It is a declared change of
  behaviour, visible in the diff. The rule judges the guard, not what is done with
  the error it returns: a caller that filters it, including the function around a
  guard written in a closure, is outside its scope, and so are the `Error`,
  `String` or `Format` methods `fmt` runs on a newly passed name. `fmt` recovers
  a panic of such a method but not one raised again while printing that panic,
  which a `defer` of the function could then recover. Only the function's own
  `defer` statements are looked for: a helper that recovers around a closure
  holding the guard is not seen, even in the same file.
* A ledger, a commit or a file that cannot be read is **unread**, and unread is
  refused, never judged as "nothing removed".

What it costs: one `git ls-tree` per commit read and hundred files the push
touches, one `git cat-file` per distinct blob, the reflogs, and three reads of
refs. The commits taken out of the push are read in bulk, whatever their number
(a rebase drops every commit of a branch once more): two git processes per
hundred of them and one for all their files. A read is bounded at 1000 git
processes, 2000 commits, 2000 reflog entries and 200000 file lookups in dropped
commits; over a bound the push is **unread**, never judged in part and never
left to the hook's timeout. The ledger is not pruned.

The host kills a hook at thirty seconds, and a killed hook ALLOWS the push. So the
hook judges under a budget of 25 seconds and, past it, **refuses** (exit 2, "stopped,
not finished"; the judgment is unread, not clean). The type checker that resolves
which function a call reaches runs under its own 5 second budget, and a package
whose generic functions spell a type parameter twice in a result and are called from
two places (the shape that doubles the checker's work per nesting) is not checked at
all: both are an UNREAD refusal. A helper counts as answering for a guard moved into
it only where the function that lost the guard calls it on a path that can run: a
call after a `return`, in a `go` statement, under a constant-false branch or
short-circuit, whose result is discarded, or made with constants alone, answers
nothing. A guard whose function was renamed and edited in the same commit, in a file
that holds an uncalled function with no refusal of its own, is answered by a helper
only if that function calls it; where the heir cannot be told, the push is refused.
Known limits: a commit amended away is read only while git still has it and one
of three reflogs names it: HEAD's, back to its last checkout from another
commit; the checked-out branch's; and that of each local branch standing on a
commit of the push. Nothing else is read, so it is no longer seen after `git
reflog expire` or `git gc`, once the branch that was at it is deleted or stands
outside the push, or when reflogs were switched off while it was made; this
guards against a mistake and a shortcut, not against someone who arranges the
refs of a clone. A HEAD with no reflog is unread. What the remote's default
branch reaches is upstream's: a rebase onto it that is undone removed nothing.
The hook judges what HEAD is: `gitpush origin other-branch` from a checkout of a
different branch is judged by the wrong commit, and a branch merged by number
(`ghmerge`) was judged when it was pushed. A removal that was pushed and
squash-merged is excused only when the default branch holds what the branch held
in that file; a file the branch created and then deleted is held by neither, so
that fold is refused and the author's trailer lifts it.
The push is looked for in the reflog of the remote-tracking ref (`fetch`, `pull`,
`update by push` entries, the newest 16 distinct commits), so a
force-push that replaced the draft after a squash-reset still excuses it. Known
limit: `git fetch --prune`, or deleting the remote branch, deletes that reflog
with the ref, and the removal is then refused (the trailer lifts it); several
merge bases are not told apart, and one is taken. Both fail closed.
A branch made
by `checkout -b` at a commit holds what that commit holds; a file behind a
custom build tag holds no copy; a function that moves and has a guard edited in
the same commit is not followed.

A guard whose function **gained results** is still the same guard when its
returns still hand back what they did and every added value is a zero literal:
added on the left (`return nil, err` made `return nil, nil, err`), or anywhere
the signatures show (`return nil, false` made `return nil, "", false`). The old
result types must be a subsequence of the new ones, so a reorder or a retype is
refused; where repeated types allow several layouts, every one must hold. An
added named local is not a zero literal and is refused.

Otherwise the push is refused, and **`MUTSWEEP_SKIP` does not reach it**. The
text says: removing a guard to quiet mutsweep is refused practice; write the test
that asserts both sides of it, add a seam so a test can force the path, or
restructure so the check has one home; a survivor you believe unkillable goes to
an independent reviewer. The one way through is public and carries a reason, a
trailer in a commit of the pushed range:

    Refusal-Removed: mutsweep/hook.go:judge: len(xs) == 0: callers already validate, see #123

`<file>:<func>: <condition>: <reason>`, with `Type.Method` for a method, and
`<condition>` the removed guard's condition exactly as the refusal prints it
(`refusal removed  <file>:<func>  if <condition>`; it may hold colons and
backticks, the line is matched by prefix, never split). One line answers ONE
removal: a trailer is matched per removed condition, not per function, so a
function that loses two guards needs two lines, and two removals of an identical
condition need two identical lines. The refusal prints the exact line to write.
A line whose condition names no removed condition answers nothing and is said, on
every push that removes a guard, allowed ones included (a push that removes
nothing reads no trailer, to keep its git cost, so says nothing; the old form
`<file>:<func>: <reason>` is such a line); a line for a condition that a newer
line already answers is said as that, and one that keeps the placeholder
`<reason>` answers nothing. The reason is printed to the user on the allowed push
and stays in git history. A trailer without a reason answers nothing, and there
is no variable.

⚠ **Limits**, said rather than implied:

* a line binds to (file, function, condition text), not to one particular guard:
  with several refusals of identical text in one function, a line answers
  whichever of them is removed;
* the condition is compared as text: a check moved into a helper under other
  variable names is read as deleted (a trailer says so, in public);
* deleting a guard while *adding* an unrelated one to the same function reads as
  an edit (the new one is swept and must be held, the deletion is not seen);
* a call is followed to the one declaration the type checker resolves it to, in
  the package's built files: a bare call to a plain function, a selector call
  (`e.helper()`) to a method, by receiver and name. What it cannot show is
  followed to nothing, so a guard moved there is a removal (a trailer answers
  it): a method of an imported type or variable, an interface method, a func
  field, a method promoted through an embedded field, a local closure or an
  element of a local, and every selector call of a package whose checker fails
  or is over its time budget (a type error elsewhere in the package does not
  matter). A function with one copy per platform is answered for only by what
  EVERY copy holds: each copy, whether the native build includes it or a file
  the build leaves out, must keep the guard, or the guard is read as removed.
  A name that another platform declares as something other than a function (a
  variable, a constant, a type) is not followed either. A copy in a file of
  another package name is another declaration and answers for nothing. The
  counters are per declaration. What a function that vanished held
  is netted against what a new function holds before it is called new, so a
  rename, or a function made a method, moves no guard;
* a function, or a whole file, that no longer exists leaves its refusals with it:
  that is **said** to the user, not refused, unless the same condition survives
  anywhere in the package (a rename, a feature removed);
* only the package's own directory is searched: a check moved to another package
  is a removal;
* generated files are the generator's.

## Why it is a program and not a one-liner

A green test says nothing on its own. It says something once you have seen
it go red for the reason it claims to guard — and the only way to see that
is to break the code on purpose and watch.

That had been a throwaway `perl -0pi -e` per mutation, about **twenty-five
times in one session**: an ad-hoc regex, an ad-hoc restore, and no record
afterwards of which mutations were actually tried. Three things went wrong
in those twenty-five. Each is now impossible rather than a matter of care.

| what went wrong | what it looked like | what happens now |
| --- | --- | --- |
| the regex matched nothing | the "mutation" ran against **unchanged code**, the test passed, and that read as the test being weak | exact text, never a pattern; **zero matches is refused** before anything runs |
| the mutant did not compile | not a failing test — **no test at all**, and identical to a real failure in a `grep FAIL` | build failures are told apart and reported as *"proves nothing"* |
| the restore was forgotten | a deliberate defect left in a tree, carried by the next commit | restored whatever happens, **including on SIGINT** — and the write itself is atomic, so no handler has to run for the file to survive |

⛔ **A restore on a signal is not enough, and it took a lost file to see it.**
Measured 2026-11-21: a `mutsweep` was killed (exit 137 — **SIGKILL**) while
sweeping `go-fleettools/prwait`, and left `quota.go` at **zero bytes**. Not
mutated, not half-written: 434 lines gone, `wc -l` answering 0. The cause was
`os.WriteFile`, which **truncates and then writes** — between those two steps
the file is empty on disk, and SIGKILL cannot be trapped, so the signal
handler above could never have covered it.

The window no longer exists. Every mutation and every restore now writes a
temporary file in the target's own directory and **renames** it over the
target, so at each instant the file holds either all of its old contents or
all of the new ones. The pattern was already here, in `mutsweep/record.go`:
the ledger was written atomically and the source code was not.

⚠ The file that was emptied happened to be committed, so nothing was lost. An
hour of uncommitted work would have been.

⛔ **A swept file keeps the mode it had**, and that now takes doing. A rename
installs a *new inode*, which carries the temporary file's `0o600`, so an
executable or a group-readable source would have come back private after every
mutation. The mode is read off the target and handed back — read **once**, in
the writer, rather than by each caller: the callers that used to stat the file
themselves each gained an error path that cannot be reached, since a stat
failing after the same file has just been read is a race no test can arrange.
`mutsweep` reported two of them as surviving, and it was right to.

A replacement matching **twice** is refused too: replacing both is a larger
mutation than the one being described, and the report would name the small
one.

## The verdict is the point

| exit | meaning |
| --- | --- |
| **0** | the command failed → the mutation was **caught**; something covers this |
| **1** | the command passed → `THE SUITE SURVIVED IT. Nothing covers this.` |
| **2** | refused (no match, ambiguous match) or the mutant did not compile |

A hole is reported in those words rather than as a bare non-zero exit,
because the whole value of running this is learning which of the three you
are looking at.

`-expect-pass` inverts it, for a change that must **not** matter — a comment
reflowed, a constant renamed. A suite that goes red on one of those is
pinning its own shape rather than a behaviour.

`-name` labels the mutation for the report; without it the first line of the
replaced text is used.

## It is pointed at itself

A verifier nobody verifies is the thing it exists to prevent. Unit tests
cover the no-op mutation, the ambiguous one, the caught one, the
**surviving** one, restoration after success / failure / a command that does
not exist, the build failure, and both directions of `-expect-pass`.

CI adds an end-to-end selfcheck through the built binary, which a unit test
cannot replace:

| arm | expected |
| --- | --- |
| break the ambiguity guard | the test covering it goes red → **exit 0** |
| reword a comment | nothing goes red → **exit 1**, saying the suite survived |
| then `git diff --exit-code` | the file is back |

Three operating systems, because this tool edits files, spawns processes
and traps signals — and the first version of one test shelled out to a
`.sh`, which Windows cannot execute, so the command failed to *start* and
that read as the command failing.

And the classifier is **fuzzed**, because it is a parser of two grammars it
does not control — the plain output of `go test`, and the test2json event
stream — and every defect it had ever had was found by a hand-built fixture,
which is to say by *imagining* the input:

```
go test -run xxx -fuzz FuzzClassify ./mutsweep/
go test -run xxx -fuzz FuzzReadersKeepAVerdictAboutATest ./mutsweep/
```

They assert what must hold for **every** input, never the verdict of any one
of them — a fuzzer has no oracle for "is this red a panic", and writing one
would mean reimplementing the rule beside itself, so the two would agree by
construction and measure nothing. What they assert is that it answers at all,
that the verdict is one of exactly the two values this stage decides, that a
reading asked in JSON which fell back to text agrees with the plain reading,
and that **no verdict is ever recorded about a test with no name**. The last
of those found the `--- Expected` defect above in 15.56 s, where the unit
suite and a selfcheck on three operating systems had not. Reduced crashers
are committed under `mutsweep/testdata/fuzz/`, so they replay in plain
`go test`.

## What it does not do

It does not **generate** mutations. Frameworks that do produce thousands and
leave you to judge them; this takes the one you can already name — the line
you suspect is unguarded — and answers that single question in a second.

It does not know Go. `-from`/`-to` are exact text and the command is
anything that exits non-zero on failure, so it works on any language whose
tests you can run from a shell.

BSD-3-Clause.
