# Milho predictability audit (2026-12-14)

What made Milho behave unexpectedly, what was fixed, and what is left.
Every fixed item has a case in `interpreter/semantics_test.go`; the whole
suite passes under `go test -race`.

## Fixed

### Scopes (the root cause of most surprises)
Function parameters used to be stored on the function body's syntax tree, and
`def` always wrote globals. One shared, mutable scope per function body meant:

- **Recursion overwrote the caller's parameters.** `(+ (f (- n 1)) n)` read the
  innermost call's `n`; `(f 4)` returned 0 instead of 10.
- **Closures didn't close.** `(adder 5)` and `(adder 10)` both added 10.
- **`def` inside a function leaked into the globals.**
- **Concurrent HTTP handlers corrupted each other** and crashed the process
  with `concurrent map read and map write`.
- A function held in a parameter or `let` couldn't be called, and
  `((fn (x) x) 1)` crashed with a nil pointer.

Now every call and `let` gets its own environment (`mir.Env`), functions
capture the environment they were created in, and `def` defines in the
current scope. The syntax tree is never mutated, so evaluation is safe to run
concurrently; `TestConcurrentHandlers` runs 200 overlapping requests with
recursion and closures under the race detector.

### Strings
- Every string operation (`str`, `split`, `replace`, `read`, HTTP bodies…)
  re-ran escape processing, so data containing a backslash changed as it
  moved through a program. That made a pizzakv command injection possible in
  guestbookd. Escapes are now processed once, when a literal is read.
- The escape pass itself ran in the wrong order (`"a\\nb"` became `a\` + newline).
- A string literal ending in a backslash swallowed the rest of the file; an
  unterminated string was silently truncated. Both are now handled or reported.
- `split` and `join` trimmed `"` characters from the data.
- `len` counted characters while `substring`/`index-of` counted bytes; all
  three count characters now.
- Tokenizer: a `;` inside a string, or a `(` inside a comment, broke parsing.
  The tokenizer also kept its position in package globals (a data race).

### Numbers
`lang.md` promises fractions, but `+ - * /` ignored denominators: `(/ 1 3)` was
0 and `(+ 1/3 2/3)` was 0. Arithmetic is now exact (`math/big`), overflow is an
error instead of a silent wrap, `-2/4` reads as `-1/2`, `1/0` is rejected,
JSON `1.5` becomes `3/2` instead of `1`, and `quot`/`rem` give whole-number
division. Type errors such as `(- "a" 1)` used to panic.

### Evaluation rules
- **Unknown symbols are errors.** They used to evaluate to themselves, so a
  typo printed its own name. This hid a real bug in `examples/map.milho`
  (`(map-get m year)` instead of `'year`).
- **Truthiness:** `Nil` and the empty list are false (they used to be true);
  only `False` and `Nil` are false. The empty list equals `Nil`.
- `=` on maps depended on Go's random map order; maps now print sorted.
- Calling something that isn't a function reports it instead of crashing.
- Go panics inside built-ins become Milho errors instead of killing the process.

### Built-ins
- `list` printed the session instead of building a list (old behavior: `symbols`).
- `(exit n)` always exited 1; `(exit)` and `(exit 0)` now exit 0.
- `+rest` variadics never worked, rest arguments weren't evaluated, and
  multi-arity `defn` (documented) wasn't supported.
- `car` of a one-item list returned Nil; `car`/`cdr` of Nil errored.
- `cons` and `range` didn't evaluate their arguments.
- `map` re-evaluated list items, so mapping over a list of lists ran them as calls.
- `map-get`/`map-set`/`map-delete` only took symbol keys, so the standard
  library's own `request-header` could not work.
- Ten built-ins discarded evaluation errors and then dereferenced nil.
- `exec` of a missing command panicked; `exec-code`/`-stdout`/`-stderr` too.
- `map-from-json` turned `null` into a Go nil that crashed later.
- `Bool?` compared against `'Bool` (the type is `Boolean`).
- `import` ran a module again on every import and resolved paths only against
  the working directory. Modules now run once per session, define globals, and
  are also looked up next to the importing file.
- New: `len`, `filter`, `reduce`, `getenv`, `> <= >=` (chained, numbers or
  strings), `quot`, `rem`.

### HTTP server
- Handlers received their parameters as globals of the request session.
- No header timeout (a slow client could hold a connection forever) and no
  body limit; now `ReadHeaderTimeout` 10s and a 10 MB body cap (413).

## Breaking changes to know about
1. Unknown symbols are errors: quote symbols used as values (`'year`).
2. `Nil` and `()` are false in `if`.
3. `def` inside a function is local; define globals at the top level.
4. `print`/`println` separate arguments with one space and add no trailing space.
5. `(/ a b)` returns a fraction; use `quot` for the old integer division.
6. `(list ...)` builds a list; `(symbols)` lists definitions.
7. `index-of`/`substring` use character positions (same as before for ASCII).

## Still open, by priority
1. **Shared mutable maps.** Values are shared between HTTP requests and
   `map-set` mutates in place, so handlers stay serialized
   (`SerializeHTTPHandlers`). Immutable maps (map-set returning a copy) would
   allow concurrent handlers.
2. **No error values.** `make-error`/`is-error` and `defmacro` are documented
   in `lang.md` but not implemented (now marked as planned). Any error aborts
   the whole handler; a `try` form or error values would let code recover.
3. **Handler errors leak internals.** A failing handler answers 500 with the
   Milho call stack in the body.
4. **No tail calls.** Recursion over a long list grows the Go stack; prefer
   `map`/`filter`/`reduce`, or add a loop form.
5. **`exec` has no timeout**, and `http-fetch` responses are capped at 4 MB.
6. **`random-string` is not for secrets** (use `random-token`).
7. `map-keys` returns symbols while JSON keys are strings; `\u` escapes are
   not supported in string literals.
