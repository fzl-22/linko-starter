# Linko

This project is refactored from **Linko** (originally from the Logging and Observability in Go course on [Boot.dev](https://www.boot.dev/)) to practice production backend patterns and explore observability tools further (including Prometheus, Grafana, `pprof`, and New Relic).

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
    database/                             # GORM Postgres connector (with New Relic datastore callbacks) & Goose migrator
    httpserver/                           # GoFiber v3 server + global middlewares (metrics, request ID, slog, New Relic)
    observability/                        # Structured slog logger (tint + lumberjack) & New Relic agent setup
    security/                             # Bcrypt password hasher (with New Relic + stack trace)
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

1. **Start the stack (PostgreSQL 18, Linko, Prometheus, Grafana):**
   ```sh
   make docker-up
   ```

   `docker compose up` builds the Linko image from the `Dockerfile` and starts it on `http://localhost:8899`. Add your `NEW_RELIC_LICENSE_KEY` to `.env` to enable New Relic (the app still runs without it, with tracing disabled).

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

5. **Build and run Linko natively (traces → New Relic):**
   ```sh
   cp .env.example .env # optional; add your NEW_RELIC_LICENSE_KEY there
   make run
   ```

   See [Tracing with New Relic](#tracing-with-new-relic) for details.

## Run with Docker

The `Dockerfile` is a multi-stage build: a `golang:1.27-alpine` builder produces a static binary (`CGO_ENABLED=0`), and the runtime image is a minimal Alpine with CA certificates (needed for the New Relic agent's HTTPS ingest) running as a non-root user.

The Linko service in `docker-compose.yaml` reads your `.env` (optional; `required: false`), overrides `DB_HOST`/`DB_PORT`/`PORT` for the compose network, waits for Postgres to be healthy, and exposes the app on `http://localhost:8899`. Its Docker healthcheck hits `GET /healthz`.

`stop_grace_period` is set to `15s` — keep it above `SHUTDOWN_TIMEOUT` so graceful shutdown and the New Relic flush finish before Docker sends SIGKILL. Prometheus scrapes the app at `linko:8899` inside the compose network.

> OS-level log collection via a `newrelic-infra` sidecar is not included in this stack. App-level logs go to New Relic Logs through the Go agent (`NEW_RELIC_APP_LOG_FORWARDING_ENABLED`).

To rebuild and restart just the app:

```sh
docker compose up -d --build linko
docker compose logs -f linko
```

## Configuration

Linko is configured via environment variables, a `.env` file, or CLI flags (in that order of precedence). Notable settings:

| Variable | Default | Description |
| --- | --- | --- |
| `PORT` | `8899` | HTTP listen port |
| `DB_HOST` | `localhost` | PostgreSQL host |
| `DB_PORT` | `5432` | PostgreSQL port |
| `DB_USER` | `linko` | PostgreSQL user |
| `DB_PASSWORD` | `linko` | PostgreSQL password |
| `DB_NAME` | `linko` | PostgreSQL database name |
| `ENV` | `development` | Runtime environment (`development`, `staging`, `production`, `test`) |
| `SHUTDOWN_TIMEOUT` | `10s` | **Single shared deadline** for graceful shutdown (server drain + trace flush). Keep it below Docker's default `docker stop` SIGKILL window (`--time=10`), or extend the window with e.g. `docker stop --time=15`. |
| `NEW_RELIC_LICENSE_KEY` | *(empty)* | 40-character New Relic ingest API key. When empty, Linko starts with tracing disabled. |
| `NEW_RELIC_APP_NAME` | `linko` | Application name shown in the New Relic UI (up to 3 `;`-separated rollup names). |
| `NEW_RELIC_APP_LOG_FORWARDING_ENABLED` | `true` | Forward application logs to New Relic Logs. |
| `NEW_RELIC_AI_MONITORING_ENABLED` | `false` | Collect AI (LLM) monitoring events. |
| `NEW_RELIC_CUSTOM_INSIGHTS_EVENTS_MAX_SAMPLES_STORED` | `10000` | Max custom events buffered per harvest cycle (`0`–`100000`). |
| `AUTO_MIGRATE` | `true` | Run Goose migrations on startup |

## Tracing with New Relic

Linko uses New Relic's native Go agent (`github.com/newrelic/go-agent/v3`) together with the official **gofiber v3 plugin** (`github.com/gofiber/contrib/v3/newrelic`) for automatic per-request transactions. It does **not** use OpenTelemetry: there is no OTLP exporter, and the `OTEL_*` variables no longer apply.

The agent settings below are read into Linko's config like every other setting (environment variables, `.env`, or CLI flags via Viper). The remaining `NEW_RELIC_*` variables (e.g. `NEW_RELIC_ENABLED`, `NEW_RELIC_LOG_LEVEL`) are picked up by the agent directly from the environment:

| Variable | Default | Description |
| --- | --- | --- |
| `NEW_RELIC_LICENSE_KEY` | *(empty)* | 40-character ingest API key. **Required** for tracing; when empty Linko starts with tracing disabled. |
| `NEW_RELIC_APP_NAME` | `linko` | Application name shown in the New Relic UI. |
| `NEW_RELIC_APP_LOG_FORWARDING_ENABLED` | `true` | Forward application logs to New Relic Logs. |
| `NEW_RELIC_AI_MONITORING_ENABLED` | `false` | Collect AI (LLM) monitoring events (e.g. from LangChain/OpenAI instrumentation). |
| `NEW_RELIC_CUSTOM_INSIGHTS_EVENTS_MAX_SAMPLES_STORED` | `10000` | Max custom events buffered per harvest cycle (agent hard max is `100000`). |
| `NEW_RELIC_ENABLED` | `true` (with a key) | Set to `false` to disable the agent. |

To run against New Relic:

```sh
cp .env.example .env # optional
# either in .env ...
NEW_RELIC_LICENSE_KEY=<your-license-key>
# ... or exported in the shell:
export NEW_RELIC_LICENSE_KEY=<your-license-key>
make run
```

Notes:

- The fiber plugin middleware starts a **transaction per HTTP request** (skipping `/healthz`, `/readyz`, and `/metrics` probes). Handlers and auth instrument work with **segments** (`handler.*`, `auth.validate_password`), GORM queries are recorded automatically as Postgres **datastore segments** (with table, operation, parameterized SQL, and DB instance details), `5xx` errors report root-cause stack traces and redacted attributes via `NoticeError`, and outbound destination checks use `newrelic.NewRoundTripper` for **external segments** with distributed-tracing headers and upstream status codes.
- Trace data leaves your machine to New Relic's cloud, with retention bounded by your plan.

## Health & Readiness

- `GET /healthz` — liveness probe. Always returns `200` while the process is running.
- `GET /readyz` — readiness probe. Returns `200` while serving traffic and `503` once graceful shutdown begins, so Kubernetes/load balancers stop routing traffic before the server drains.
