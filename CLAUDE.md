# CLAUDE.md

Guidance for Claude Code (claude.ai/code) when working in this repository.

## Working principles

**Think before coding.** State assumptions explicitly. When ambiguity exists, present interpretations and ask rather than guessing silently. Push back if a simpler approach exists.

**Surgical changes.** Touch only what the task requires. Don't refactor, reformat, or "improve" adjacent code. Match existing style even if you'd do it differently. If unrelated dead code is spotted, mention it — don't remove it.

**Goal-driven execution.** For bugs: write a test that reproduces it, then fix it. For features: define success criteria before implementing. Multi-step tasks get a brief plan (`step → verify`) upfront.

**Simplicity first.** Minimum code that solves the problem. No speculative features, no abstractions for single use, no flexibility that wasn't requested.

## Commands

```bash
make help              # every target
make up && make migrate && make run   # local API on :8080 (needs .env, see .env.example)
make test              # unit tests + architecture rules, no Docker
make test-integration  # + PostgreSQL tests (testcontainers, or TEST_DATABASE_URL)
make lint              # golangci-lint v2 (config: .golangci.yml)
make check             # what CI runs: lint + integration tests with -race + govulncheck
make migration module=project name=add_things   # new SQL migration in internal/modules/project/migrations/
make migrate-down module=project                 # roll back a module's latest migration
go test ./internal/modules/project/service/... -run TestCreateProject   # single test
go test ./internal/archtest/                     # dependency rules only
go test -tags integration ./internal/modules/project/repository/...   # repository tests (PostgreSQL)
```

Local auth: `AUTH_MODE=dev` makes the bearer token the user id (`Authorization: Bearer alice`, or `alice:admin` for roles).

## Architecture

Modular monolith: one binary, one PostgreSQL database, business code split into **modules** under `internal/modules/<module>/`, each with the classic layers inside. Shared folders hold no business code. Every folder has a `README.md` (in French). Read `internal/README.md` (map, rules), `internal/modules/README.md` (module anatomy, cross-module rules) and `docs/architecture.md` before structural changes.

Inside a module (`internal/modules/<m>/`):

| Package | Role | May import (internal) |
|---|---|---|
| root (`module.go`) | Wires the module (repository → service → controller), exposes `New(Deps)`, `Routes()`, its public port (`API()`), event handlers and `Migrations()` | its whole module, `kernel`, `infrastructure/*`, `utils/*`, other modules' `contract` |
| `contract/` | Public API for other modules: read ports (`Projects`), shared sentinels (`ErrProjectNotFound`), events (`ProjectDeleted`) | `kernel`, `utils/apperr`; never `net/http`, `database/sql`, pgx, go-redis, chi |
| `model/` | Entities, invariants, business errors, the module's ports (`ProjectRepository`) | its `contract`, other modules' `contract`, `utils/apperr`; never `net/http`, `database/sql`, pgx, go-redis, chi |
| `service/` | Use cases; ports injected through the constructor; implements the contract ports (`ProjectAPI`); shared options `WithClock`, `WithIDGenerator` in `service.go` | its `model` and `contract`, other modules' `contract`, `kernel`, `utils/*` except `utils/httpx`; never `net/http`, `database/sql`, pgx, go-redis, chi |
| `repository/` | PostgreSQL implementations of the model ports, in the module's schema | its `model` and `contract`, `kernel`, `infrastructure/database`, `utils/*`; never `net/http`, chi |
| `repository/repositorytest/` | Test kit: in-memory fakes, `<Interface>Contract` suites | same as `repository` |
| `dto/` | JSON request/response types and `To<Entity>Response` conversions | its `model` and `contract`, `utils/*` |
| `controller/` | HTTP handlers + `Routes()`; declares the service interface it consumes (`controller.ProjectService`) | its `service`, `dto`, `model`, `contract`, `utils/*`, `infrastructure/auth` |
| `migrations/` | Embedded goose SQL for the module's PostgreSQL schema (same name as the module) | nothing internal |

Shared folders:

| Folder | Role | May import (internal) |
|---|---|---|
| `internal/kernel/` | Ports shared by every module (`Transactor`, `AuditRecorder`, `Publisher`) and the in-process event bus (`Bus`, `Subscribe`); `kernel/kerneltest` holds `Tx`, `AuditRecorder`, `Publisher` doubles | `utils/apperr` only; never `net/http`, `database/sql`, pgx, go-redis, chi |
| `internal/middleware/` | Cross-cutting HTTP middleware; declares the small interfaces it consumes (consumer side) | `utils/*`, `infrastructure/auth` |
| `internal/infrastructure/{auth,cache,database,health,metrics,server}` | Connections to the outside world; no business code. `database/dbtest` is a test kit | `infrastructure/*`, `utils/*` |
| `internal/utils/{actor,apperr,httpx,logging,requestid}` | Small stateless helpers | `utils/*` |
| `internal/config/` | Environment configuration | nothing internal |
| `internal/app/` | The API's composition root: `modules.go` (`Migrations()`, `newModules`: builds modules in dependency order, passes contract ports, subscribes event handlers), `router.go` (middleware order, route mounting, access policy), servers | anything except a module's inner packages (only its root and `contract`) |
| `cmd/` | Thin `main()` calling a testable `run()`. A scheduled job (`cmd/retention`) is its binary's composition root: it builds the module it uses | same as `app`, plus `internal/app` |
| `api/` | OpenAPI document and Swagger UI | nothing internal |

Global rules:

- A module imports nothing from another module but its `contract` package. Only `internal/app` and `cmd/*` import a module, and only its root or `contract`.
- A module owns its PostgreSQL schema (`project.projects`): its SQL never names another module's schema, and no foreign key crosses schemas. Cross-module consistency goes through events.
- Cross-module reads go through a contract port passed by `internal/app` in the module's `Deps`; cross-module reactions go through contract events on `kernel.Bus`, subscribed in `internal/app/modules.go`. The bus is synchronous: handlers run in the publisher's context and transaction, and an error rolls everything back. Slow or external work needs an outbox (not provided).
- Only `cmd/*` imports `internal/app`; nothing imports `cmd/*`.
- No production package imports a test kit (`repositorytest`, `kerneltest`, `dbtest`); `_test.go` files may.
- A folder holding Go files (even only tests) that is not a known layer, under `internal/` or inside a module, fails `internal/archtest`. A new layer means updating `layers`/`moduleLayers` and `rules` in `internal/archtest/arch_test.go` and `internal/README.md`.
- These rules are enforced by `internal/archtest`; fix the design rather than the test.

The `project` module is the reference example across every layer: copy it for a new module (`docs/adding-a-module.md`). The `audit` module (no HTTP, no contract) keeps the audit trail. Naming: one file per entity and layer (`model/project.go`, `repository/project_repository.go`, `service/project_service.go`, `dto/project_dto.go`, `controller/project_controller.go`). A module may hold several entities, so prefix identifiers with the entity (`ErrProjectNotFound`, `NewProjectService`). The unprefixed helpers of `repository/project_repository.go` (`row`, `columns`, `mapErr`) are the exception; prefix a new entity's ones (`invoiceRow`, `mapInvoiceErr`). Packages have the same names in every module: alias another module's contract on import (`projectcontract`).

## Conventions

### Errors
- Handlers have the signature `func(w http.ResponseWriter, r *http.Request) error` and are wrapped with `httpx.Handle`. Never panic to report an error and never write error responses by hand.
- Business errors are `*apperr.Error` sentinels declared in the module's `model` (`apperr.NotFound("project.not_found", …)`); those other modules must recognise live in its `contract` and are re-exported by the model (`model.ErrProjectNotFound = contract.ErrProjectNotFound`). The `Kind` decides the HTTP status (`httpx.StatusFor`); the `Code` (`<entity>.<reason>`) is a stable public identifier — never rename an existing code.
- Wrap with context using `fmt.Errorf("doing x: %w", err)`. Non-`apperr` errors become opaque 500s (logged, never shown).
- Resources owned by someone else are reported as not found (404), never forbidden.

### HTTP
- Bind input with `httpx.Bind[T]` (JSON body) and `httpx.BindQuery` (`query:"name"` tags), using types from the module's `dto`; validate with `validate` tags. Invariants are still enforced by the `model` constructors.
- Responses go through explicit DTO conversion functions (`dto.ToProjectResponse`); never serialize model types.
- List endpoints embed `httpx.PageQuery` and return `httpx.List[T]` (`{"data": [...], "page": {...}}`).
- The authenticated user comes from `currentUser(r)` (`controller/controller.go` of each module; a new module copies it).
- Access policy (`RequireAuth`, `RequireRole`) is declared in `internal/app/router.go`, not in controllers.
- Routes are exposed by the module root (`Module.Routes()`) and mounted in `internal/app/router.go`.
- Every route must be documented in `api/openapi.yaml`; `TestRoutesMatchOpenAPI` fails otherwise.

### Data
- SQL is handwritten in the module's `repository`, with schema-qualified table names. Always use `r.db.Q(ctx)` so calls join the transaction started by `db.WithinTx`.
- Services open transactions through `kernel.Transactor` (`s.tx.WithinTx`); the module root passes `*database.DB` for it.
- Translate driver errors into model errors in the repository (`database.UniqueViolation`, `database.IsNoRows`).
- Migrations: goose SQL files in `internal/modules/<m>/migrations/`, with working `Up` and `Down`, touching only the module's schema (created by the migrator; one version table per schema). New modules are listed in `app.Migrations()`. Never modify a migration that has been applied anywhere — add a new one.
- Sensitive mutations record a `kernel.AuditEvent` through `kernel.AuditRecorder` (implemented by the audit module) inside the same transaction, and return its error.
- Events for other modules are published with `kernel.Publisher` inside the same transaction, after the writes, and their error is returned.
- A service needing a cache or an external client gets an interface declared in its module's `model`, using only simple or standard types (`City(ctx, lat, lon float64) (string, error)`): the client in `internal/infrastructure/<name>` satisfies it without importing the module (archtest forbids that import), `internal/app` passes it in the module's `Deps`, and the module root wires it. When the interface needs model types (a client returning `model.Forecast`, a cache decorator around a `model.ProjectRepository`), the adapter or decorator lives in the module root (`modules/<m>/forecast_adapter.go`), the only package of the module that may import both; it translates types and calls the cache, nothing more. See `docs/architecture.md` (« Cache et services externes »).

### Tests
- Handwritten fakes in each module's `repository/repositorytest`, no generated mocks. A repository fake must pass the same `<Interface>Contract` as the PostgreSQL implementation; `kerneltest.Tx`, `kerneltest.AuditRecorder` and `kerneltest.Publisher` are plain test doubles without a contract. Another module's contract port is replaced by a small handwritten fake in the test.
- Service and controller tests use the fakes (`repositorytest.NewProjectRepository()`, `kerneltest.Tx{}`, `&kerneltest.AuditRecorder{}`, `&kerneltest.Publisher{}`).
- Tests live in external packages (`<layer>_test`). Shared helpers sit in entity-neutral files of each module: `mount`, `client`, `decode` in `controller/controller_test.go`, `steppingClock` in `service/service_test.go` (a new module copies them). Entity test helpers and test names carry the entity (`newProjectServer`, `TestProjectCRUD`, `newProjectService`, `TestCreateProject`).
- Integration tests carry `//go:build integration` and use `dbtest.Main(m, sets...)` / `dbtest.New(t)` (one fresh database per test). A module's repository package has a single `TestMain` that migrates only that module's schema (`dbtest.Main(m, project.Migrations())`); `internal/app` migrates every module (`app.Migrations()...`).

### Configuration
- Environment variables only, declared with type and default in `internal/config/config.go` and listed in `.env.example`. Production safety rules belong in `Config.Validate`. Infrastructure packages never read configuration: `internal/app` maps it to their `Options`.

### Documentation
- Human-facing docs (`README.md` files, `docs/*.md`) are written in French; code and code comments in English.
- When a layer's conventions or rules change, update its `README.md` and `internal/README.md`.
