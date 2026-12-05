# Linko

This project is refactored from **Linko** (originally from the Logging and Observability in Go course on [Boot.dev](https://www.boot.dev/)) to practice production backend patterns and explore observability tools further (including OpenTelemetry, Prometheus, Grafana, Jaeger, `pprof`, and New Relic).

It has been restructured into a **Modular (Package-by-Feature) Clean Architecture** with manual **Dependency Injection**, **Viper** configuration (with sanitization & validation), **GoFiber v3**, **PostgreSQL 18 + GORM** (using native database-generated **UUIDv7** primary keys and `UUID` audit columns), and **Goose** migrations (with built-in UTC timestamp prefixes and PostgreSQL session advisory locking), while preserving all original features and observability capabilities.

## Project Structure

```text
bin/                                      # Compiled binaries (gitignored)
cmd/linko/main.go                         # Composition root wiring platform & feature modules
internal/
  build/                                  # Build-time GitSHA & BuildTime metadata
  config/                                 # Viper configuration (.env, env vars, pflag, sanitize & validate)
  pkg/
    audit/                                # Shared UUID audit fields & GORM audit columns
    errattr/                              # Generic structured slog.Attr error wrapper
  platform/                               # Shared cross-cutting infrastructure
    database/                             # GORM Postgres connector & Goose migrator (with advisory lock)
    httpserver/                           # GoFiber v3 server + global middlewares (metrics, request ID, slog, OTel)
    observability/                        # Structured slog logger (tint + lumberjack) & OTel tracer setup
    security/                             # Bcrypt password hasher (with OTel + stack trace)
  modules/                                # Bounded feature modules (each with Clean Architecture sub-layers)
    user/                                 # User & authentication module
      domain/                             # User entity (UUIDv7), errors, UserRepository & PasswordHasher interfaces
      usecase/                            # AuthUsecase business logic
      repository/                         # GORM UserModel & PostgresUserRepository
      delivery/http/                      # POST /api/login handler & BasicAuth middleware
      module.go                           # Module DI constructor & RouteRegistrar
    url/                                  # URL shortening, redirect & stats module
      domain/                             # ShortURL (UUIDv7), RedirectStats, repository & DestinationChecker interfaces
      usecase/                            # URLUsecase business logic
      repository/                         # PostgresShortURLRepository, PostgresStatsRepository & HTTPDestinationChecker
      delivery/http/                      # /api/shorten, /api/urls, /api/stats, /:shortCode handlers
      module.go                           # Module DI constructor & RouteRegistrar
	    system/                               # UI, metrics, health, & debug diagnostics module
	      delivery/http/                      # /, /metrics, /healthz, /readyz, /debug/shutdown, /debug/pprof/* handlers
	      module.go                           # Module DI constructor & RouteRegistrar
migrations/                               # Timestamped SQL migrations managed by Goose
scripts/                                  # Helper load/testing scripts (e.g. spamredirect.sh)
web/                                      # Embedded frontend UI (index.html)
```

## Quick Start

1. **Start infrastructure (PostgreSQL 18, Prometheus, Grafana, Jaeger):**
   ```sh
   make docker-up
   ```

2. **Run database migrations (also runs automatically on startup with advisory locking):**
   ```sh
   make migrate-up
   make migrate-status
   ```

3. **Create a new Goose migration:**
   ```sh
   make migrate-create NAME=add_new_column
   ```

4. **Run unit tests:**
   ```sh
   make test
   ```

5. **Build and run Linko:**
   ```sh
   cp .env.example .env # optional
   make build
   OTEL_EXPORTER_OTLP_TRACES_INSECURE=true OTEL_SERVICE_NAME=linko ./bin/linko
   ```

## Configuration

Linko is configured via environment variables, a `.env` file, or CLI flags (in that order of precedence). Notable settings:

| Variable | Default | Description |
| --- | --- | --- |
| `PORT` | `8899` | HTTP listen port |
| `DATABASE_URL` | `postgres://linko:linko@localhost:5432/linko` | PostgreSQL DSN |
| `ENV` | `development` | Runtime environment (`development`, `staging`, `production`, `test`) |
| `SHUTDOWN_TIMEOUT` | `10s` | **Single shared deadline** for graceful shutdown (server drain + trace flush). Keep it below Docker's default `docker stop` SIGKILL window (`--time=10`), or extend the window with e.g. `docker stop --time=15`. |
| `AUTO_MIGRATE` | `true` | Run Goose migrations on startup |

## Health & Readiness

- `GET /healthz` — liveness probe. Always returns `200` while the process is running.
- `GET /readyz` — readiness probe. Returns `200` while serving traffic and `503` once graceful shutdown begins, so Kubernetes/load balancers stop routing traffic before the server drains.
