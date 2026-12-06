# Linko

This project is refactored from **Linko** (originally from the Logging and Observability in Go course on [Boot.dev](https://www.boot.dev/)) to practice production backend patterns and explore unified observability using structured `slog` (with PII redaction), Go `pprof`, and **New Relic** (APM, Distributed Tracing, Datastore & External segments, Logs in Context, and Errors Inbox).

It has been restructured into a **Modular (Package-by-Feature) Clean Architecture** with manual **Dependency Injection**, **Viper** configuration (with sanitization & validation), **GoFiber v3**, **PostgreSQL 18 + GORM** (using native database-generated **UUIDv7** primary keys and `UUID` audit columns), and **Goose** migrations (with built-in UTC timestamp prefixes and PostgreSQL session advisory locking).

## Project Structure

```text
bin/                                      # Compiled binaries (gitignored)
cmd/linko/main.go                         # Composition root wiring platform & feature modules
internal/
  build/                                  # Build-time GitSHA & BuildTime metadata (-ldflags)
  config/                                 # Viper configuration (.env, env vars, pflag, sanitize & validate)
  pkg/
    audit/                                # Shared UUID audit fields & GORM audit columns
    errattr/                              # Generic structured slog.Attr error wrapper
  platform/                               # Shared cross-cutting infrastructure
    database/                             # GORM Postgres connector, New Relic datastore plugin & Goose migrator
    httpserver/                           # GoFiber v3 server + global middlewares (probes, New Relic, request ID, slog)
    observability/                        # Context-aware slog (tint + lumberjack + New Relic Logs), redaction & NoticeError
    security/                             # Bcrypt password hasher (with New Relic segment + stack trace)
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
    system/                               # UI, health probes, & debug diagnostics module
      delivery/http/                      # /, /healthz, /readyz, /debug/shutdown, /debug/pprof/* handlers
      module.go                           # Module DI constructor & RouteRegistrar
migrations/                               # Timestamped SQL migrations managed by Goose
scripts/                                  # Helper load/testing scripts (e.g. spamredirect.sh)
web/                                      # Embedded frontend UI (index.html)
```

## Quick Start

1. **Start the stack (PostgreSQL 18 + Linko):**
   ```sh
   cp .env.example .env # optional; add your 40-char NEW_RELIC_LICENSE_KEY to enable New Relic
   make docker-up
   ```

   `make docker-up` injects `GIT_SHA` and `BUILD_TIME`, builds the Linko image from `Dockerfile`, and starts Linko on `http://localhost:8899` (the app runs cleanly without a New Relic key, with cloud telemetry disabled).

2. **Run database migrations manually (also runs automatically on startup with advisory locking):**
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

5. **Build and run Linko natively on the host:**
   ```sh
   make run
   ```

## Run with Docker

The `Dockerfile` is a multi-stage build: a `golang:1.27-alpine` builder produces a static binary (`CGO_ENABLED=0`) stamped with `GitSHA` and `BuildTime` via `-ldflags`, and the runtime image is a minimal Alpine with `ca-certificates` (for HTTPS calls to New Relic ingest and destination URL checks) and `tzdata`, running as a non-root user.

`stop_grace_period` in `docker-compose.yaml` is set to `15s` — keep it above `SHUTDOWN_TIMEOUT` (`10s` default) so HTTP connection draining and the New Relic telemetry flush finish before Docker sends `SIGKILL`.

To rebuild and tail logs for just the app container:

```sh
make docker-build
docker compose up -d linko
docker compose logs -f linko
```

## Configuration

Linko is configured via `.env`, environment variables, or CLI flags (later sources override earlier ones). All values are sanitized and validated on startup:

| Variable | Default | Description |
| --- | --- | --- |
| `PORT` | `8899` | HTTP listen port (`--port` / `-p`) |
| `DB_HOST` | `localhost` | PostgreSQL host |
| `DB_PORT` | `5432` | PostgreSQL port |
| `DB_USER` | `linko` | PostgreSQL user |
| `DB_PASSWORD` | `linko` | PostgreSQL password (URL-escaped automatically when building the DSN) |
| `DB_NAME` | `linko` | PostgreSQL database name |
| `DB_SSL_ENABLED` | `false` | Enforce `sslmode=require` (preserving `verify-ca`/`verify-full`) when `true`, or `sslmode=disable` when `false` |
| `DB_MAX_OPEN_CONNS` | `25` | Maximum open PostgreSQL connections |
| `DB_MAX_IDLE_CONNS` | `10` | Maximum idle PostgreSQL connections (`<= DB_MAX_OPEN_CONNS`) |
| `DB_CONN_MAX_LIFETIME` | `5m` | Maximum lifetime of a pooled connection |
| `ENV` | `development` | Runtime environment (`development`, `staging`, `production`, `test`; aliases `dev`, `stage`, `prod`) |
| `LINKO_LOG_FILE` | *(empty)* | Optional path for JSON rotating file logs via Lumberjack |
| `SHUTDOWN_TIMEOUT` | `10s` | Shared deadline for graceful HTTP drain + New Relic trace/log flush |
| `AUTO_MIGRATE` | `true` | Run Goose migrations on startup under a PostgreSQL session advisory lock (`--auto-migrate`) |
| `NEW_RELIC_LICENSE_KEY` | *(empty)* | 40-character New Relic ingest key. When empty, Linko runs with New Relic disabled. |
| `NEW_RELIC_APP_NAME` | `linko` | Application name in New Relic (supports up to 3 `;`-separated rollup names) |
| `NEW_RELIC_APP_LOG_FORWARDING_ENABLED` | `true` | Forward `INFO+` `slog` records to New Relic Logs (with Logs in Context) |
| `NEW_RELIC_AI_MONITORING_ENABLED` | `false` | Enable New Relic AI monitoring events |
| `NEW_RELIC_CUSTOM_INSIGHTS_EVENTS_MAX_SAMPLES_STORED` | `10000` | Max custom events buffered per harvest cycle (`0`–`100000`) |

---

## Observability Stack (End-to-End)

Linko uses a unified **New Relic** pipeline for APM metrics, Go runtime telemetry, distributed tracing, database & external call breakdowns, correlated structured logs (**Logs in Context**), and **Errors Inbox**, paired with local `slog` outputs (`stderr` + optional rotating file) and on-demand Go **`pprof`** profiling.

### Architecture Overview

```mermaid
flowchart LR
    Client["Client / Browser"] -->|"HTTP Request (optional X-Request-ID)"| MW["Fiber Middleware Pipeline"]

    subgraph Linko["Linko Service (Go + Fiber v3)"]
        MW --> Handlers["HTTP Handlers & Auth (Custom Segments)"]
        Handlers --> Usecases["Clean Architecture Usecases (slog InfoContext / ErrorContext)"]
        Usecases --> GORM["GORM + newRelicPlugin (DatastoreSegments)"]
        Usecases --> HTTPOut["HTTPDestinationChecker (NewRoundTripper ExternalSegments)"]
        MW --> Slog["slog Multi-Pipeline (WrapContextHandler + ReplaceAttr)"]
        Usecases --> Slog
        Handlers -->|"5xx HTTPError -> NoticeError"| NRSDK["New Relic Go Agent (APM + Runtime + Trace + Log Buffers)"]
        GORM --> NRSDK
        HTTPOut --> NRSDK
        Pprof["/debug/pprof/* (BasicAuth)"]
    end

    GORM -->|"SQL"| PG[("PostgreSQL 18")]
    HTTPOut -->|"GET + W3C traceparent"| ExtURL["Target Long URL"]

    Slog -->|"DBG+ colored text"| Stderr["Container stderr (tint)"]
    Slog -->|"INF+ JSON (optional)"| FileLog["Rotating File (Lumberjack)"]
    Slog -->|"INF+ LogData (txn.RecordLog)"| NRSDK

    Dev["Developer (go tool pprof)"] -->|"Authenticated"| Pprof
    NRSDK -->|"HTTPS Harvest & Shutdown Flush"| NRCloud["New Relic Cloud (APM, Traces, Databases, Logs, Errors Inbox)"]
```

### Request Lifecycle & Correlation Flow

Every inbound request is correlated across **HTTP headers**, **structured logs**, **distributed traces**, and **error events** using three identifiers: `request_id` (`X-Request-ID`), `trace.id`, and `span.id`.

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant M as Fiber Middlewares
    participant H as Handler & Usecase
    participant D as Outbound HTTP / GORM
    participant L as slog (Context + Redact)
    participant NR as New Relic Agent

    C->>M: POST /api/shorten (Basic Auth)
    Note over M: 1. markProbeContext: skips NR for /healthz and /readyz
    M->>NR: 2. newrelicmw: StartTransaction("POST /api/shorten") -> ctx
    M->>NR: 3. RequestID: generate/validate X-Request-ID, txn.AddAttribute("request_id"), WithRequestID(ctx)
    M->>H: 4. RequestLogger -> BasicAuth (segment: auth.validate_password) -> Handler (segment: handler.shorten_link)
    H->>D: Verify target URL via newrelic.NewRoundTripper (10s timeout)
    D->>NR: ExternalSegment (injects traceparent + captures upstream status)
    H->>D: shortURLRepo.Create(ctx) via GORM
    D->>NR: DatastoreSegment (Postgres short_urls INSERT + parameterized SQL)
    H->>L: logger.InfoContext(ctx, "Successfully generated short code", ...)
    L->>NR: WrapContextHandler adds request_id -> ReplaceAttr redacts PII -> txn.RecordLog (adds trace.id + span.id)
    alt 5xx Internal Error
        H->>NR: HTTPError -> observability.NoticeError(ctx, err) (pkg/errors stack + redacted errattr)
    end
    H-->>M: HTTP Response
    M->>L: RequestLogger.LogAttrs(ctx, "Served request", ...)
    L->>NR: txn.RecordLog (root span.id + trace.id + request_id)
    M->>NR: txn.SetWebResponse(status) & txn.End()
    M-->>C: 201 Created (X-Request-ID header)
```

### How Each Pillar Works

#### 1. Structured Logging, Context Propagation & PII Redaction
- **Multi-sink `slog` pipeline (`internal/platform/observability/logger.go`):**
  - **Console (`os.Stderr`):** `tint` handler at `DEBUG` level (`DBG`, `INF`, `WRN`, `ERR`), auto-disabling ANSI colors when `stderr` is not a TTY (e.g. Docker logs).
  - **Rotating file (`LINKO_LOG_FILE`):** Optional `lumberjack` rotator (`1 MB` max size, `28` days max age, `10` compressed backups) writing structured JSON at `INFO` level.
  - **New Relic Logs:** When `NEW_RELIC_LICENSE_KEY` is set and `NEW_RELIC_APP_LOG_FORWARDING_ENABLED=true`, `newRelicLogHandler` forwards `INFO+` records via `txn.RecordLog` (attaching `trace.id` and the active segment's `span.id`) or `app.RecordLog` outside a request.
- **Build & host enrichment:** Every logger instance is pre-enriched with `git_sha`, `build_time` (injected at build time via `-ldflags`), `env`, and `hostname`.
- **Automatic `request_id` injection (`WrapContextHandler`):** `RequestID` middleware validates or generates `X-Request-ID` (`<= 128` chars, no control characters), echoes it in the response header, attaches it to the New Relic transaction (`txn.AddAttribute("request_id", ...)`), and stores it in `c.Context()`. `WrapContextHandler` automatically injects a root-level `request_id` attribute into every `InfoContext` / `ErrorContext` call across handlers and usecases — even on grouped loggers.
- **Centralized PII redaction & structured error unpacking (`ReplaceAttr`):**
  - Sensitive attribute keys (`password`, `key`, `apikey`, `secret`, `pin`, `creditcardno`, `user`) are replaced with `"[REDACTED]"` across **all** sinks (console, file, New Relic Logs, and New Relic `NoticeError` attributes).
  - Any string attribute containing URL userinfo credentials (`https://user:secret@host/path`) has its password rewritten to `REDACTED`.
  - Errors logged under `"error"` are unpacked into structured groups containing `message`, `pkg/errors` `stack_trace` frames (via Go 1.27 `errors.AsType`), domain context attached via `errattr.WithAttrs`, and `errors.Join` multi-error trees (`errors.error_1`, `errors.error_2`, ...).

#### 2. APM Metrics, Distributed Tracing, Datastore & Error Tracking (New Relic)
- **Web transactions & runtime metrics (`gofiber/contrib/v3/newrelic`):** Starts a transaction named `{METHOD} {ROUTE}` (never raw paths, avoiding metric cardinality explosions), captures throughput/Apdex/latency percentiles, and collects Go runtime metrics (goroutines, heap/GC, CPU, memory) automatically.
- **Probe filtering:** `markProbeContext` + `isProbePath` skip both New Relic transactions and New Relic log forwarding for `/healthz` and `/readyz`, keeping Apdex, throughput, and ingest quota clean.
- **In-process segments:** Handlers (`handler.shorten_link`, `handler.redirect`, `handler.list_urls`, `handler.stats`, `handler.login`, `handler.index`, `handler.shutdown`) and bcrypt verification (`auth.validate_password`) record child segments so CPU-heavy work (like bcrypt hashing) is visible in trace waterfalls.
- **Automatic PostgreSQL datastore segments (`internal/platform/database/newrelic.go`):** A GORM plugin registers `Before`/`After` callbacks across `create`, `query`, `update`, `delete`, `row`, and `raw`, recording `newrelic.DatastoreSegment` with `DatastorePostgres`, table name (`users`, `short_urls`, `redirect_events`), SQL operation (`SELECT`, `INSERT`, etc.), parameterized SQL, DB host, port, and database name.
- **Outbound HTTP external segments (`HTTPDestinationChecker`):** Uses `http.Client{Timeout: 10s, Transport: newrelic.NewRoundTripper(nil)}` to propagate distributed-tracing headers (`traceparent`, `tracestate`, `newrelic`) and capture upstream HTTP status codes.
- **Errors Inbox (`observability.NoticeError`):** On any `5xx` response in `middleware.HTTPError`, the client receives a generic `"Internal Server Error"` body while the full root-cause error class, converted `pkg/errors` `[]uintptr` stack trace, and redacted `errattr` attributes are reported to `txn.NoticeError`.

#### 3. Live Profiling, Health Probes & Graceful Shutdown
- **On-demand `pprof` (`/debug/pprof/*`):** Protected behind `BasicAuth`, exposing CPU profiles (`/debug/pprof/profile`), heap/allocs (`/debug/pprof/heap`), goroutine dumps, mutex, block, and execution traces.
- **Health & readiness (`/healthz`, `/readyz`):**
  - `GET /healthz` — liveness probe; returns `200` while the process is up.
  - `GET /readyz` — readiness probe; returns `200` normally and flips atomically to `503` via `systemMod.MarkShuttingDown()` the instant `SIGINT` / `SIGTERM` (or `POST /debug/shutdown` in non-production environments) is received.
- **Coordinated shutdown budget (`cmd/linko/main.go`):**
  1. First `Ctrl+C` / `SIGTERM` unregisters signal interception (so a second `Ctrl+C` force-quits immediately) and marks `/readyz` as `503`.
  2. One shared `context.WithTimeout(..., cfg.ShutdownTimeout)` drains in-flight Fiber HTTP requests (`srv.Shutdown(shutdownCtx)`).
  3. Remaining time on that same deadline (`time.Until(deadline)`) is passed to `nrApp.Shutdown(remaining)` to flush buffered traces and logs before Docker's `stop_grace_period` expires.
  4. Deferred cleanups close the PostgreSQL pool first and the Lumberjack file rotator last.

---

## Room for Improvement

1. **Quiet probe access logs in `RequestLogger`:**
   - Docker hits `GET /healthz` every `10s`. Skipping `/healthz` and `/readyz` in `RequestLogger` (or logging them at `DEBUG` instead of `INFO`) keeps container `stderr` and Lumberjack files focused on real traffic.

2. **Dependency-aware `/readyz` & pre-drain delay:**
   - `/readyz` currently reflects shutdown state only. Adding a short-timeout (or cached) `sqlDB.PingContext` check lets orchestrators stop routing traffic to an instance that lost database connectivity.
   - Under heavy load, adding a brief configurable `SHUTDOWN_DRAIN_DELAY` (e.g. `2s`–`5s` after `/readyz` flips to `503` before `srv.Shutdown` closes listeners) gives Kubernetes Endpoints / load balancers time to observe the `503` before connections are refused.

3. **Environment-driven log level & JSON stdout in production:**
   - `NewLogger` currently writes colored `tint` text at `DEBUG` to `stderr` in all environments. Adding a `LOG_LEVEL` setting and switching `stderr` to `slog.JSONHandler` at `INFO` when `ENV=production` aligns with standard container log collectors.

4. **Host & PostgreSQL server-side telemetry in New Relic:**
   - The Go agent covers inside-the-process APM, Go runtime metrics, and client-side `DatastoreSegment` latency, which is why New Relic notes *"1 uninstrumented database"* and has no host disk/OS metrics. Adding `newrelic-infra` + `nri-postgresql` (with `pg_stat_statements` enabled on Postgres) brings host CPU/RAM/disk, DB lock contention, buffer cache hit ratio, and `sql.DB` pool custom metrics (`RecordCustomMetric`) into New Relic, paired with New Relic Alert Conditions on error rate and p99 latency.

5. **Custom business events & metrics in New Relic:**
   - Recording domain events via `app.RecordCustomEvent("LinkRedirect", ...)` or `txn.AddAttribute("short_code", ...)` lets you build NRQL dashboards for business KPIs (top redirected links, total bytes saved over time) alongside technical APM telemetry.

6. **Harden outbound destination checks (`HTTPDestinationChecker`):**
   - `Verify` currently reads the entire target response body (`io.ReadAll`) and allows arbitrary hosts. Prefer `HEAD` (falling back to `GET` with `io.LimitReader`), cap redirects, and block loopback/link-local/private CIDR ranges (`127.0.0.0/8`, `10.0.0.0/8`, `169.254.169.254`, etc.) to prevent memory exhaustion and SSRF.

7. **Vendor neutrality (New Relic SDK vs. OpenTelemetry):**
   - Using `newrelic/go-agent/v3` directly gives turnkey Logs in Context, Errors Inbox, and Datastore views with minimal setup, at the cost of importing `newrelic` in platform/delivery layers. If multi-backend portability becomes a goal, migrating instrumentation to **OpenTelemetry (`otel`)** with OTLP export decouples application code from a single vendor.

---

## Legacy Observability Architecture (Pre-New Relic)

Before consolidating onto New Relic, Linko ran a **fully self-hosted, multi-container observability stack** built incrementally across the Boot.dev course chapters (preserved in git history at commit `414fe46`).

```mermaid
flowchart LR
    Client["Client / Browser"] -->|"HTTP Request"| Linko["Linko (Go + Fiber v3)"]

    subgraph LegacyApp["Legacy Linko Instrumentation"]
        Linko --> SlogLeg["slog (tint stderr + Lumberjack JSON file)"]
        Linko --> PromEP["GET /metrics (promhttp + http_requests_total)"]
        Linko --> OTelSDK["OpenTelemetry TracerProvider (OTLP HTTP Exporter)"]
        Linko --> PprofLeg["GET /debug/pprof/* (BasicAuth)"]
    end

    Prom["Prometheus (:9090)"] -->|"Scrape /metrics (1s)"| PromEP
    Prom -->|"Scrape host metrics"| NodeExp["Node Exporter (:9100)"]
    Grafana["Grafana (:3000)"] -->|"PromQL"| Prom
    OTelSDK -->|"OTLP (:4318)"| Jaeger["Jaeger v2 (:16686 UI)"]
```

### How the Legacy Stack Worked
- **Logs (`slog`):** `tint` wrote `DEBUG+` text logs to `stderr`, and `lumberjack` wrote `INFO+` JSON logs to a local rotating file — logs lived only on disk/stdout with no automatic trace-to-log UI linking.
- **Metrics (`Prometheus` + `Node Exporter` + `Grafana`):**
  - A `Metrics` Fiber middleware incremented a `prometheus.CounterVec` (`http_requests_total{method, path, status}`), exposed alongside Go runtime/process collectors at `GET /metrics`.
  - `prometheus` (`:9090`) scraped `linko:8899/metrics` and `node-exporter:9100/metrics` (for host CPU, memory, and disk) every `1s`.
  - `grafana` (`:3000`) queried Prometheus via PromQL for dashboards.
- **Distributed Tracing (`OpenTelemetry` + `Jaeger`):**
  - `observability/tracing.go` configured an OpenTelemetry `TracerProvider` exporting spans over OTLP HTTP (`:4318`) to a local `jaegertracing/jaeger` container (`:16686` UI).
  - A custom `middleware/tracing.go` started root request spans, while handlers, repositories, and `HTTPDestinationChecker` (`otelhttp`) created child spans.
- **Profiling (`pprof`):** Exposed `/debug/pprof/*` behind `BasicAuth` (retained in the current architecture).

### Why We Migrated to the Unified New Relic Architecture
- **Eliminated overlapping infrastructure:** Running Prometheus, Node Exporter, Grafana, and Jaeger alongside Linko and Postgres required 4 extra containers and separate UIs for metrics (`:3000`), traces (`:16686`), and logs (terminal/files) without native cross-linking.
- **Correlated Signals Out of the Box:** New Relic unifies APM RED metrics, Go runtime stats, distributed traces, PostgreSQL `DatastoreSegment` query analysis, `NoticeError` stack traces, and `slog` **Logs in Context** (`trace.id` + `span.id` + `request_id`) in one place with zero sidecar containers.
