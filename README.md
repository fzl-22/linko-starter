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
    observability/                        # Context-aware slog (tint/JSON + lumberjack + New Relic Logs), redaction & NoticeError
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
      repository/                         # PostgresShortURLRepository, PostgresStatsRepository & SSRF-safe HTTPDestinationChecker
      delivery/http/                      # /api/shorten, /api/urls, /api/stats, /:shortCode handlers
      module.go                           # Module DI constructor & RouteRegistrar
    system/                               # UI, health/DB-readiness probes, & debug diagnostics module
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

`stop_grace_period` in `docker-compose.yaml` is set to `15s` — keep it above `SHUTDOWN_TIMEOUT` (`10s` default, which encompasses `SHUTDOWN_DRAIN_DELAY` + HTTP request draining + New Relic telemetry flush) so cleanup finishes before Docker sends `SIGKILL`.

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
| `LOG_LEVEL` | `info` (`prod`) / `debug` (other) | Minimum log level (`debug`, `info`, `warn`, `error`; alias `warning`) |
| `LINKO_LOG_FILE` | *(empty)* | Optional path for JSON rotating file logs via Lumberjack |
| `SHUTDOWN_DRAIN_DELAY` | `2s` | Pre-drain wait after `/readyz` flips to `503` before closing the HTTP listener (`< SHUTDOWN_TIMEOUT`) |
| `SHUTDOWN_TIMEOUT` | `10s` | Shared deadline for `SHUTDOWN_DRAIN_DELAY` + graceful HTTP drain + New Relic trace/log flush |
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
        Usecases --> HTTPOut["HTTPDestinationChecker (SSRF-Safe + NewRoundTripper)"]
        MW --> Slog["slog Multi-Pipeline (WrapContextHandler + ReplaceAttr)"]
        Usecases --> Slog
        Handlers -->|"5xx HTTPError -> NoticeError"| NRSDK["New Relic Go Agent (APM + Runtime + Trace + Log Buffers)"]
        GORM --> NRSDK
        HTTPOut --> NRSDK
        Pprof["/debug/pprof/* (BasicAuth)"]
    end

    GORM -->|"SQL"| PG[("PostgreSQL 18")]
    HTTPOut -->|"HEAD/GET + W3C traceparent"| ExtURL["Target Long URL"]

    Slog -->|"tint (dev) / JSON (prod)"| Stderr["Container stderr (LOG_LEVEL)"]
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
    H->>D: Verify target URL via SSRF-safe HEAD (fallback GET <=64KiB) + NewRoundTripper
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
- **Multi-sink, environment-aware `slog` pipeline (`internal/platform/observability/logger.go`):**
  - **Console (`os.Stderr`):** Controlled by `LOG_LEVEL` (defaults to `info` in `production` and `debug` in non-production). Writes single-line structured JSON (`slog.JSONHandler`) when `ENV=production` for container log collectors, and human-friendly `tint` text otherwise (auto-disabling ANSI colors when `stderr` is not a TTY).
  - **Rotating file (`LINKO_LOG_FILE`):** Optional `lumberjack` rotator (`1 MB` max size, `28` days max age, `10` compressed backups) writing structured JSON at `max(INFO, LOG_LEVEL)`.
  - **New Relic Logs:** When `NEW_RELIC_LICENSE_KEY` is set and `NEW_RELIC_APP_LOG_FORWARDING_ENABLED=true`, `newRelicLogHandler` forwards `max(INFO, LOG_LEVEL)` records via `txn.RecordLog` (attaching `trace.id` and the active segment's `span.id`) or `app.RecordLog` outside a request.
  - **Noise-free probe logging (`RequestLogger`):** Routine `2xx` `/healthz` and `/readyz` polls are suppressed from access logs; dependency readiness failures (e.g. PostgreSQL unreachable) are logged at `WARN` with full error details.
- **Build & host enrichment:** Every logger instance is pre-enriched with `git_sha`, `build_time` (injected at build time via `-ldflags`), `env`, and `hostname`.
- **Automatic `request_id` injection (`WrapContextHandler`):** `RequestID` middleware validates or generates `X-Request-ID` (`<= 128` chars, no control characters), echoes it in the response header, attaches it to the New Relic transaction (`txn.AddAttribute("request_id", ...)`), and stores it in `c.Context()`. `WrapContextHandler` automatically injects a root-level `request_id` attribute into every `InfoContext` / `ErrorContext` call across handlers and usecases — even on grouped loggers.
- **Centralized PII redaction & structured error unpacking (`ReplaceAttr`):**
  - Sensitive attribute keys (`password`, `key`, `apikey`, `secret`, `pin`, `creditcardno`, `user`) are replaced with `"[REDACTED]"` across **all** sinks (console, file, New Relic Logs, and New Relic `NoticeError` attributes).
  - Any string attribute containing URL userinfo credentials (`https://user:secret@host/path`) has its password rewritten to `REDACTED`.
  - Errors logged under `"error"` are unpacked into structured groups containing `message`, `pkg/errors` `stack_trace` frames (via Go 1.27 `errors.AsType`), domain context attached via `errattr.WithAttrs`, and `errors.Join` multi-error trees (`errors.error_1`, `errors.error_2`, ...).

#### 2. APM Metrics, Distributed Tracing, Datastore & Error Tracking (New Relic)
- **Web transactions & runtime metrics (`gofiber/contrib/v3/newrelic`):** Starts a transaction named `{METHOD} {ROUTE}` (never raw paths, avoiding metric cardinality explosions), captures throughput/Apdex/latency percentiles, and collects Go runtime metrics (goroutines, heap/GC, CPU, memory) automatically.
- **Probe filtering:** `markProbeContext` + `middleware.IsProbePath` skip both New Relic transactions and New Relic log forwarding for `/healthz` and `/readyz`, keeping Apdex, throughput, and ingest quota clean.
- **In-process segments:** Handlers (`handler.shorten_link`, `handler.redirect`, `handler.list_urls`, `handler.stats`, `handler.login`, `handler.index`, `handler.shutdown`) and bcrypt verification (`auth.validate_password`) record child segments so CPU-heavy work (like bcrypt hashing) is visible in trace waterfalls.
- **Automatic PostgreSQL datastore segments (`internal/platform/database/newrelic.go`):** A GORM plugin registers `Before`/`After` callbacks across `create`, `query`, `update`, `delete`, `row`, and `raw`, recording `newrelic.DatastoreSegment` with `DatastorePostgres`, table name (`users`, `short_urls`, `redirect_events`), SQL operation (`SELECT`, `INSERT`, etc.), parameterized SQL, DB host, port, and database name.
- **Hardened outbound HTTP external segments (`HTTPDestinationChecker`):** Uses `newrelic.NewRoundTripper` over a hardened `http.Transport` (`Proxy: nil`, socket-level `net.Dialer.Control` blocking loopback/private/link-local/CGNAT/reserved IPs to prevent SSRF and DNS rebinding, max `5` redirects, `HEAD` first with `GET` fallback capped at `64 KiB` via `io.LimitReader`, and a `10s` total deadline).
- **Errors Inbox (`observability.NoticeError`):** On any `5xx` response in `middleware.HTTPError`, the client receives a generic `"Internal Server Error"` body while the full root-cause error class, converted `pkg/errors` `[]uintptr` stack trace, and redacted `errattr` attributes are reported to `txn.NoticeError`.

#### 3. Live Profiling, Dependency-Aware Readiness & Graceful Shutdown
- **On-demand `pprof` (`/debug/pprof/*`):** Protected behind `BasicAuth`, exposing CPU profiles (`/debug/pprof/profile`), heap/allocs (`/debug/pprof/heap`), goroutine dumps, mutex, block, and execution traces.
- **Health & dependency-aware readiness (`/healthz`, `/readyz`):**
  - `GET /healthz` — liveness probe; returns `200` while the process is up.
  - `GET /readyz` — readiness probe; flips atomically to `503` on shutdown (`MarkShuttingDown()`) **and** verifies live PostgreSQL connectivity via a `2s`-bounded, singleflight-deduplicated `sqlDB.PingContext` check so bursts of `/readyz` calls never exhaust the DB connection pool.
- **Coordinated zero-downtime shutdown budget (`cmd/linko/main.go`):**
  1. First `Ctrl+C` / `SIGTERM` unregisters signal interception (so a second `Ctrl+C` force-quits immediately) and marks `/readyz` as `503`.
  2. One shared `context.WithTimeout(..., cfg.ShutdownTimeout)` governs the entire shutdown sequence.
  3. Waits `SHUTDOWN_DRAIN_DELAY` (`2s` default) with the HTTP listener still open so load balancers / Kubernetes Endpoints observe `/readyz = 503` before connections stop being accepted.
  4. Drains in-flight Fiber HTTP requests (`srv.Shutdown(shutdownCtx)`).
  5. Passes the remaining deadline (`time.Until(deadline)`) to `nrApp.Shutdown(remaining)` to flush buffered traces and logs before Docker's `stop_grace_period` expires.
  6. Deferred cleanups close the PostgreSQL pool first and the Lumberjack file rotator last.

---

## Room for Improvement

1. **Host & PostgreSQL server-side telemetry + Alerting in New Relic:**
   - The Go agent covers inside-the-process APM, Go runtime metrics, and client-side `DatastoreSegment` latency, which is why New Relic notes *"1 uninstrumented database"* and has no host disk/OS metrics. Adding `newrelic-infra` + `nri-postgresql` (with `pg_stat_statements` enabled on Postgres) brings host CPU/RAM/disk, DB lock contention, buffer cache hit ratio, and `sql.DB` pool custom metrics (`RecordCustomMetric`) into New Relic, paired with New Relic Alert Conditions on `5xx` rate and p99 latency.

2. **Custom business events & metrics in New Relic:**
   - Recording domain events via `app.RecordCustomEvent("LinkRedirect", ...)` or `txn.AddAttribute("short_code", ...)` lets you build NRQL dashboards for business KPIs (top redirected links, total bytes saved over time) alongside technical APM telemetry.

3. **Vendor neutrality (New Relic SDK vs. OpenTelemetry):**
   - Using `newrelic/go-agent/v3` directly gives turnkey Logs in Context, Errors Inbox, and Datastore views with minimal setup, at the cost of importing `newrelic` in platform/delivery layers. If multi-backend portability becomes a goal, migrating instrumentation to **OpenTelemetry (`otel`)** with OTLP export decouples application code from a single vendor.

---

## Observability Ecosystem Mental Model (Learning Reference)

Observability tools often feel overlapping because some tools do **one layer** of the pipeline while SaaS platforms bundle **multiple layers** together. Separating every tool into **4 layers** clarifies their exact boundaries:

```mermaid
flowchart LR
    subgraph L1["Layer 1: In-App SDKs"]
        Slog["slog / zap (JSON Logs)"]
        OTelSDK["OpenTelemetry SDK"]
        NRAgent["Vendor Agent (e.g. newrelic/go-agent)"]
        Pprof["pprof (CPU & Heap)"]
    end

    subgraph L2["Layer 2: Collectors & Shippers"]
        LogShip["Filebeat / Fluent Bit / Vector / Logstash"]
        OTelCol["OpenTelemetry Collector / ADOT"]
    end

    subgraph L3["Layer 3: Storage Backends"]
        Prom["Prometheus (Metrics TSDB)"]
        Jaeger["Jaeger / Tempo (Traces DB)"]
        Loki["Grafana Loki (Logs DB)"]
        ES["Elasticsearch (Logs + APM)"]
    end

    subgraph L4["Layer 4: UI & Alerting"]
        Grafana["Grafana"]
        Kibana["Kibana"]
        SaaS["All-in-One SaaS: New Relic / Datadog / CloudWatch (Bundles Layers 2-4)"]
    end

    Slog -->|"stdout / file"| LogShip
    OTelSDK -->|"OTLP"| OTelCol
    NRAgent -.->|"Direct HTTPS"| SaaS
    OTelSDK -.->|"Direct OTLP"| SaaS

    LogShip --> Loki
    LogShip --> ES
    OTelCol --> Prom
    OTelCol --> Jaeger
    OTelCol --> ES
    OTelCol --> SaaS

    Prom --> Grafana
    Jaeger --> Grafana
    Loki --> Grafana
    ES --> Kibana
    Pprof -->|"On-demand"| GoTool["go tool pprof"]
```

### The 4 Layers & Strict Boundaries

| Layer | Responsibility (Boundary) | Examples | Overlap Rule |
| --- | --- | --- | --- |
| **1. In-App Instrumentation** *(Inside Go code)* | Measure request timing, errors, profiles, and logs inside your process | `slog`, `pprof`, OpenTelemetry SDK (`otel`), `newrelic/go-agent` | Keep `slog` + `pprof`, and pick **one** tracing/metrics SDK (`otel` **or** a vendor agent — never both for the same spans). |
| **2. Collectors & Shippers** *(Sidecar or host daemon)* | Tail/receive telemetry, filter/redact/transform, and forward to storage | Filebeat, Fluent Bit, Vector, Logstash (**L** in ELK), Node Exporter, `newrelic-infra`, **OTel Collector** | Filebeat, Fluent Bit, Vector, and Logstash all ship logs — pick **one**. OTel Collector can route Traces + Metrics + Logs over OTLP to any backend. |
| **3. Storage Engines** *(Databases per signal)* | Store and index high-volume time-series numbers, trace spans, or log documents | **Metrics:** Prometheus; **Traces:** Jaeger, Grafana Tempo; **Logs:** Elasticsearch (**E** in ELK), Grafana Loki | Open-source tools typically use one specialized database per signal (except Elasticsearch, which indexes logs, traces, and metrics as documents). |
| **4. Visualization & Alerts** *(Dashboards & search UI)* | Query Layer 3 storage, render charts/waterfalls, and trigger alerts | **Grafana**, **Kibana** (**K** in ELK) | Grafana excels at metrics & multi-datasource dashboards; Kibana is purpose-built for Elasticsearch full-text search and Elastic APM. |

### The 3 Standard Stack Bundles Used in Industry

Rather than mixing tools arbitrarily, production teams generally choose **one** of three cohesive stacks:

1. **All-in-One SaaS (Linko's current setup -> New Relic / Datadog):**
   - **You run:** Layer 1 (`slog` + `newrelic/go-agent` + `pprof`).
   - **Platform provides:** Layers 2 + 3 + 4 (Metrics DB + Traces DB + Logs DB + Dashboards + Errors Inbox + Alerting in a single UI).

2. **CNCF / LGTM Stack (Prometheus + Grafana + Loki + Tempo/Jaeger):**
   - **Layer 1:** `slog` (JSON) + OpenTelemetry SDK (`otel`)
   - **Layer 2:** OpenTelemetry Collector + Fluent Bit/Promtail + Node Exporter
   - **Layer 3:** Prometheus (metrics) + Loki (logs) + Jaeger or Tempo (traces)
   - **Layer 4:** **Grafana** as the single UI across all three databases

3. **ELK / Elastic Stack (Elasticsearch + Logstash/Filebeat + Kibana):**
   - **Layer 1:** `slog` (JSON) + OpenTelemetry SDK (`otel`, if using Kibana APM traces/metrics)
   - **Layer 2:** Filebeat / Fluent Bit / OpenTelemetry Collector (+ optional Logstash for heavy parsing)
   - **Layer 3:** **Elasticsearch**
   - **Layer 4:** **Kibana**
   - *Practical note for Linko:* Because `NewLogger` already emits structured JSON to `stderr` (`ENV=production`) and `LINKO_LOG_FILE`, shipping **logs only** to ELK or AWS CloudWatch Logs requires **zero Go code changes** (just Filebeat/Fluent Bit/CloudWatch log driver). You only need **OpenTelemetry (`otel`)** if you also want Kibana APM or AWS X-Ray distributed traces and metrics.

---

## Legacy Observability Architecture (Pre-New Relic)

Before consolidating onto New Relic, Linko ran a **fully self-hosted, multi-container observability stack** built incrementally across the Boot.dev course chapters (preserved in git history at tag `legacy-self-hosted` / commit `414fe46`).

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
