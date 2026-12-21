# AGENTS.md — stage prompter

Rules for coding agents in this repository. Private project; no team suite applies.

## Repository profile
- **Language:** Go 1.27 (module `teleprompter`), frontend plain JS/CSS without build step
- **Base branch:** main · linear history · no ticket prefix
- **Setup:** `. ./.envrc` before plain `go` commands (keeps Go caches in `.go/`; `make` sets this itself)
- **Test:** `make test` (vet + all tests) · single test: `go test ./internal/web -run TestName`
- **Run:** `make run` → http://localhost:8080 · stage screen `/display?role=box` · restart after any change (UI is embedded)
- **Pi build:** `make bundle` (linux/arm64, CGO off)
- **External tools:** poppler (`pdftotext`, `pdfinfo`, `pdftoppm`), needed by tests too

## 1. Core principles
- **The code is the ground truth.** Versions here may be newer than your training data (e.g. Go 1.27); don't "fix" them.
- **Verify before claiming.** Trace claims to the code; say what was verified and what wasn't; show failing test output.
- **Smallest change that fixes the actual defect**, no drive-by refactors. Before a larger refactor, write the tests that hold it in place.
- **Agents don't commit or push unasked.** Commit messages: subject line only, imperative, no body.
- **Nothing outside the repo:** no writes to `~/go`, global git config or system files. A fix that lives outside goes to the user as a diff.

## 2. Design: lean Go
- **Simple, readable code over clever or complex code.** Prefer the obvious solution a reader understands at first glance, even if it is a few lines longer: plain loops over abstractions, concrete types over generics, explicit code over indirection. Add an abstraction only when it removes real duplication or complexity.
- **Standard library first:** `net/http` mux, `database/sql`, `log/slog`, `embed`. A new dependency needs a reason a few lines of code can't cover. No web frameworks, ORMs, DI containers or mocking libraries.
- **Package by domain, not by layer.** One package per concept (`navigator`, `lyrics`, `store`, `footswitch`); no `util`, `common`, `models`, `services`.
- **Wiring lives in `cmd/prompter/main.go`.** Constructors take their dependencies as arguments; no globals for state.
- **Interfaces are small and defined by the consumer**, added only when a second implementation or a test fake really needs one (example: `lyrics.PDF`). Accept interfaces, return concrete types.
- **No pass-through methods.** When logic moves, callers use the new home directly.
- **No reflection** in domain code; explicit fields and functions.
- **No queries in loops.** Fetch in one query (joins, `IN`), then index in a map (example: `store.GetProgram`).
- **Early returns over nesting.** Go has no ternary; a short `if` with an early return is the idiom.
- **Inline single-use variables** unless the name explains something.

## 3. Value objects and domain modelling (DDD where it pays off)
- **Value objects are plain structs or named types**, passed by value and compared with `==` (example: `navigator.Pos{ItemID, Page}`; a named type like `type SetID int64` where mixing up values is a real risk). They are Go's answer to Java records. No getters or setters; exported fields when there's no invariant.
- **Invariants live in a constructor or validating method**, `NewX(...) (X, error)` or `x.Valid()`, with unexported fields when the invariant must hold. Make the zero value useful or invalid on purpose, and say which.
- **Typed constants over bare strings** for closed sets, with a `Valid()` method (example: `navigator.Action`).
- **Pure domain core:** decisions without I/O live in their own package and are table-tested (`navigator.Apply` is the model). Handlers and the store orchestrate; they don't decide.
- **Aggregates:** a program owns its sets and items; rules that span them (an item only moves within its program) are enforced in one place (`store.MoveItem`), not in handlers.
- **Don't add layers for plain CRUD.** DDD vocabulary is for real domain rules (navigation, page layout, import), not ceremony.

## 4. Errors, context, concurrency
- **Wrap errors with context:** `fmt.Errorf("import %s: %w", name, err)`. Sentinel errors for cases callers branch on (`store.ErrNotFound`), checked with `errors.Is` or `errors.As`.
- **Map errors to HTTP once, at the edge** (`writeErr`). Either log or return an error, never both. No `panic` outside `main` and tests.
- **`ctx context.Context` is the first parameter** of anything doing I/O; never stored in structs.
- **Every goroutine has an owner and an exit** (ctx cancel or close). Every mutex says what it guards. Tests touching concurrency run with `-race`.

## 5. Tests
- **Integration tests over unit tests wherever practical.** Test through the real path: `httptest` server + real SQLite in `t.TempDir()` + real poppler. `internal/web/server_test.go` has the `env` helper; new API tests are a few lines. Unit tests are for pure logic with many cases (`navigator`, `lyrics.Parse`) or for what the real path can't reach (timing, hardware).
- **Assert outcomes:** state after the call, returned values, error cases. Never only "no error" or call counts.
- **Table-driven tests** for pure logic. Hand-written fakes over mocks (`footswitch` `fakeTimers`).
- **Every bug fix gets a test that would have caught it.**
- **Test-only usage is no usage:** production code called only from tests is dead; delete it.

## 6. Review checklist (before saying "done")
- `make test` passes; `gofmt -l internal cmd tools` is empty.
- **Dead code:** check whole touched files, not only changed lines, for unused functions, fields, routes and CSS.
- **Comments say why, never what.** Doc comments only when they add information beyond the name. No TODO or FIXME tags; note open work in the plan or an issue.
- **Migrations in `internal/store/store.go` are append-only.** Never edit one that is committed; add a new one.
- **Backups:** a schema change must keep `RestoreFrom` working (the backup is migrated first; tables are copied with `SELECT *`).
- **Pi constraints:** offline on stage (vendor frontend libs, no CDNs), CGO-free, arm64. Data only under the data dir (the USB stick); the root is read-only.

## 7. Frontend
- **Plain JS, no build step, no framework.** DOM via the `h()` helper in `app.js`; text via `textContent`, never `innerHTML` with data.
- **Clients hold no state that matters.** On an SSE `change` event they refetch; the server decides.
- **Wrap every `localStorage` access in try/catch;** use it only for per-device preferences.
- **CSS:** colours as custom properties; `[hidden]` must keep winning over `display` rules.

## 8. Domain language
- **Program:** a gig or other structure, with ordered **sets**.
- **Set:** an ordered list of **items**.
- **Item:** one place of a **song** in a set; the same song can be in several items. The display points at items.
- **Page:** what fits on one screen at the current font size; counted by the **stage screen** (box display, `?role=box`), or by a tablet when no stage screen is connected.
- **Anchor line:** first line of a page; tablets with other font sizes use it to show the same spot.
- **Follower:** a tablet mirroring the stage screen. **Free mode:** a tablet browsing on its own.
- **Singer marker:** `@Name`, `@A+B`, `@all` in lyrics text.
