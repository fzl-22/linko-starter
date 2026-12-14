# Linko

This project is refactored from **Linko** (originally from the Logging and Observability in Go course on [Boot.dev](https://www.boot.dev/)) to practice production backend patterns and explore vendor-neutral unified observability using structured `slog` (with PII redaction), Go `pprof`, and **OpenTelemetry (`otel` -> OTLP HTTP)** — exporting traces, APM & Go runtime metrics, database & external HTTP telemetry, correlated logs (**Logs in Context**), and exception stack traces (**Errors Inbox**) to **New Relic** (`https://otlp.nr-data.net`) or any OTLP-compatible backend (OpenTelemetry Collector, Elastic APM, Grafana/Jaeger, AWS CloudWatch/ADOT).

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
    database/                             # GORM Postgres connector, OpenTelemetry DB plugin & Goose migrator
    httpserver/                           # GoFiber v3 server + global middlewares (probes, OTel, request ID, slog)
    observability/                        # OpenTelemetry OTLP SDKs, context-aware slog (tint/JSON + lumberjack + OTLP Logs), redaction & RecordError
    security/                             # Bcrypt password hasher (with OTel child span + stack trace)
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
      repository/                         # PostgresShortURLRepository, PostgresStatsRepository & SSRF-safe HTTPDestinationChecker (otelhttp)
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
   cp .env.example .env # optional; set OTEL_EXPORTER_OTLP_ENDPOINT + OTEL_EXPORTER_OTLP_HEADERS to export telemetry
   make docker-up
   ```

   To send all telemetry (APM Summary, Transactions, Databases, External Services, Logs in Context, and Errors Inbox) directly to **New Relic** via OTLP:
   ```env
   OTEL_SERVICE_NAME=linko
   OTEL_EXPORTER_OTLP_ENDPOINT=https://otlp.nr-data.net
   OTEL_EXPORTER_OTLP_HEADERS=api-key=<YOUR_40_CHAR_NEW_RELIC_LICENSE_KEY>
   ```
   *(Use `https://otlp.eu01.nr-data.net` for EU accounts, or `http://localhost:4318` for a local OpenTelemetry Collector / Jaeger v2. When `OTEL_EXPORTER_OTLP_ENDPOINT` is empty, Linko runs cleanly with remote telemetry disabled.)*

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

The `Dockerfile` is a multi-stage build: a `golang:1.27-alpine` builder produces a static binary (`CGO_ENABLED=0`) stamped with `GitSHA` and `BuildTime` via `-ldflags`, and the runtime image is a minimal Alpine with `ca-certificates` (for HTTPS calls to OTLP endpoints and destination URL checks) and `tzdata`, running as a non-root user.

`stop_grace_period` in `docker-compose.yaml` is set to `15s` — keep it above `SHUTDOWN_TIMEOUT` (`10s` default, which encompasses `SHUTDOWN_DRAIN_DELAY` + HTTP request draining + OpenTelemetry trace/metric/log flush) so cleanup finishes before Docker sends `SIGKILL`.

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
| `SHUTDOWN_TIMEOUT` | `10s` | Shared deadline for `SHUTDOWN_DRAIN_DELAY` + graceful HTTP drain + OpenTelemetry OTLP flush |
| `AUTO_MIGRATE` | `true` | Run Goose migrations on startup under a PostgreSQL session advisory lock (`--auto-migrate`) |
| `OTEL_SERVICE_NAME` | `linko` | Logical `service.name` resource attribute reported in traces, metrics, and logs |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | *(empty)* | Base OTLP/HTTP endpoint URL (`https://otlp.nr-data.net`, `http://otel-collector:4318`, etc.). Empty disables OTLP export. |
| `OTEL_EXPORTER_OTLP_HEADERS` | *(empty)* | Comma-separated `key=value` headers sent with OTLP exports (e.g. `api-key=<40-char-NR-key>`) |
| `OTEL_LOG_FORWARDING_ENABLED` | `true` | Forward `max(INFO, LOG_LEVEL)` `slog` records via OTLP `/v1/logs` with automatic `trace_id`/`span_id` correlation |
| `OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE` | *(auto)* | `delta` or `cumulative`. Defaults to `delta` for `*.nr-data.net` (New Relic best practice) and `cumulative` otherwise |

---

## Observability Stack (End-to-End Vendor-Neutral OpenTelemetry)

Linko uses **zero vendor-specific Go SDKs**. All in-process instrumentation uses standard **OpenTelemetry (`go.opentelemetry.io/otel`)** exported over **OTLP/HTTP** (`/v1/traces`, `/v1/metrics`, `/v1/logs`), paired with local `slog` outputs (`stderr` + optional rotating file) and on-demand Go **`pprof`** profiling. Switching between **New Relic**, **OpenTelemetry Collector**, **Elastic APM**, **Grafana LGTM**, or **AWS ADOT/CloudWatch** is purely an environment variable change (`OTEL_EXPORTER_OTLP_ENDPOINT` + `OTEL_EXPORTER_OTLP_HEADERS`).

### Architecture Overview

```mermaid
flowchart LR
    Client["Client / Browser"] -->|"HTTP Request (W3C traceparent + X-Request-ID)"| MW["Fiber Middleware Pipeline (OTel + RequestID + RequestLogger)"]

    subgraph Linko["Linko Service (Go + Fiber v3)"]
        MW --> Handlers["HTTP Handlers & Auth (Child Spans)"]
        Handlers --> Usecases["Clean Architecture Usecases (slog InfoContext / ErrorContext)"]
        Usecases --> GORM["GORM + otelPlugin (Client Spans + db.client.operation.duration)"]
        Usecases --> HTTPOut["HTTPDestinationChecker (SSRF-Safe + otelhttp.NewTransport)"]
        MW --> Slog["slog Multi-Pipeline (WrapContextHandler + ReplaceAttr)"]
        Usecases --> Slog
        Handlers -->|"5xx HTTPError -> RecordError"| OTelSDK["OpenTelemetry SDK (TracerProvider + MeterProvider + LoggerProvider + Runtime)"]
        MW -->|"http.server.request.duration"| OTelSDK
        GORM --> OTelSDK
        HTTPOut --> OTelSDK
        Pprof["/debug/pprof/* (BasicAuth)"]
    end

    GORM -->|"SQL"| PG[("PostgreSQL 18")]
    HTTPOut -->|"HEAD/GET + W3C traceparent"| ExtURL["Target Long URL"]

    Slog -->|"tint (dev) / JSON (prod)"| Stderr["Container stderr (LOG_LEVEL + trace_id/span_id)"]
    Slog -->|"INF+ JSON (optional)"| FileLog["Rotating File (Lumberjack)"]
    Slog -->|"INF+ otellog.Record"| OTelSDK

    Dev["Developer (go tool pprof)"] -->|"Authenticated"| Pprof
    OTelSDK -->|"OTLP/HTTP (/v1/traces, /v1/metrics, /v1/logs)"| Backend["Any OTLP Receiver: New Relic / OTel Collector / Elastic / Grafana"]
```

### Request Lifecycle & Correlation Flow

Every inbound request is correlated across **HTTP headers**, **local & OTLP structured logs**, **distributed traces**, **RED histograms**, and **exception events** using three identifiers: `request_id` (`X-Request-ID`), `trace_id`, and `span_id`.

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant M as Fiber Middlewares
    participant H as Handler & Usecase
    participant D as otelhttp / GORM
    participant L as slog (Context + Redact)
    participant OT as OpenTelemetry SDK (OTLP)

    C->>M: POST /api/shorten (Basic Auth)
    Note over M: 1. markProbeContext + OTel(): skips /healthz and /readyz
    M->>OT: 2. Extract W3C traceparent -> Start SpanKindServer -> ctx
    M->>OT: 3. RequestID: generate/validate X-Request-ID, span.SetAttributes("request_id"), WithRequestID(ctx)
    M->>H: 4. BasicAuth (span: auth.validate_password) -> Handler (span: handler.shorten_link)
    H->>D: Verify target URL via SSRF-safe HEAD (fallback GET <=64KiB) + otelhttp.NewTransport
    D->>OT: SpanKindClient + http.client.request.duration + injects outbound traceparent
    H->>D: shortURLRepo.Create(ctx) via GORM
    D->>OT: SpanKindClient ("INSERT short_urls") + db.client.operation.duration
    H->>L: logger.InfoContext(ctx, "Successfully generated short code", ...)
    L->>OT: WrapContextHandler adds request_id/trace_id/span_id -> ReplaceAttr redacts PII -> OTel Logger.Emit(ctx, rec)
    alt 5xx Internal Error
        H->>OT: HTTPError -> observability.RecordError(ctx, err) (exception event + pkg/errors stack + redacted errattr)
    end
    H-->>M: HTTP Response (restores server span ctx)
    M->>L: RequestLogger.LogAttrs(ctx, "Served request", ...)
    M->>OT: SetName("POST /api/shorten"), Record http.server.request.duration, span.End()
    M-->>C: 201 Created (X-Request-ID header)
```

### How Each Pillar Works

#### 1. Structured Logging, Trace Correlation & PII Redaction
- **Multi-sink, environment-aware `slog` pipeline (`internal/platform/observability/logger.go`):**
  - **Console (`os.Stderr`):** Controlled by `LOG_LEVEL` (defaults to `info` in `production` and `debug` in non-production). Writes single-line structured JSON (`slog.JSONHandler`) when `ENV=production` for container log collectors (CloudWatch, Fluent Bit, Filebeat), and human-friendly `tint` text otherwise (auto-disabling ANSI colors when `stderr` is not a TTY).
  - **Rotating file (`LINKO_LOG_FILE`):** Optional `lumberjack` rotator (`1 MB` max size, `28` days max age, `10` compressed backups) writing structured JSON at `max(INFO, LOG_LEVEL)`.
  - **OpenTelemetry Logs (`otel_log_handler.go`):** When `OTEL_EXPORTER_OTLP_ENDPOINT` is set and `OTEL_LOG_FORWARDING_ENABLED=true`, `otelLogHandler` converts `max(INFO, LOG_LEVEL)` `slog.Record`s into `otellog.Record`s and emits them with `ctx` so `sdklog` attaches wire-level `TraceId` and `SpanId` automatically for **Logs in Context**.
  - **Noise-free probe logging (`RequestLogger`):** Routine `2xx` `/healthz` and `/readyz` polls are suppressed from access logs; dependency readiness failures (e.g. PostgreSQL unreachable) are logged at `WARN` with full error details.
- **Build & host enrichment:** Every logger instance is pre-enriched with `git_sha`, `build_time` (injected at build time via `-ldflags`), `env`, and `hostname` (matching OpenTelemetry `Resource` attributes `service.version`, `deployment.environment.name`, and `host.name`).
- **Automatic `request_id`, `trace_id`, and `span_id` injection (`WrapContextHandler`):** `RequestID` middleware validates or generates `X-Request-ID` (`<= 128` chars, no control characters), echoes it in the response header, sets `request_id` on the OpenTelemetry server span, and stores it in `c.Context()`. `WrapContextHandler` injects root-level `request_id`, `trace_id`, and `span_id` attributes into **every** context-aware `slog` record (including local JSON `stderr` and grouped loggers).
- **Centralized PII redaction & structured error unpacking (`ReplaceAttr`):**
  - Sensitive attribute keys (`password`, `key`, `apikey`, `secret`, `pin`, `creditcardno`, `user`) are replaced with `"[REDACTED]"` across **all** sinks (console, file, OTLP Logs, and OpenTelemetry `exception` span events).
  - Any string attribute containing URL userinfo credentials (`https://user:secret@host/path`) has its password rewritten to `REDACTED`.
  - Errors logged under `"error"` are unpacked into structured groups containing `message`, `pkg/errors` `stack_trace` frames (via Go 1.27 `errors.AsType`), domain context attached via `errattr.WithAttrs`, and `errors.Join` multi-error trees (`errors.error_1`, `errors.error_2`, ...).

#### 2. OpenTelemetry APM Metrics, Distributed Tracing, Databases & Errors
- **Web transactions & RED metrics (`internal/platform/httpserver/middleware/otel.go`):** Extracts inbound W3C `traceparent`/`baggage`, starts a `SpanKindServer` span named `{METHOD} {ROUTE}` (defaulting unmatched `404` routes to `"/*"` to prevent metric cardinality explosions), and records the standard `http.server.request.duration` histogram (`unit: "s"`) with `http.request.method`, `http.route`, `http.response.status_code`, `url.scheme`, and `error.type` (on `5xx`) — populating APM Summary, Transactions, Throughput, and Error Rate charts in New Relic and Grafana/Elastic.
- **Go runtime metrics & smart temporality (`internal/platform/observability/telemetry.go`):** Registers `go.opentelemetry.io/contrib/instrumentation/runtime` on `MeterProvider` (goroutines, heap/GC, memory, CPU) and automatically selects **Delta** temporality when exporting to `*.nr-data.net` (and **Cumulative** otherwise).
- **Probe filtering:** `markProbeContext` + `middleware.IsProbePath` skip OpenTelemetry spans, RED histograms, and OTLP log forwarding for `/healthz` and `/readyz`.
- **In-process child spans:** Handlers (`handler.shorten_link`, `handler.redirect`, `handler.list_urls`, `handler.stats`, `handler.login`, `handler.index`, `handler.shutdown`) and bcrypt verification (`auth.validate_password`) record child spans so CPU-heavy work is visible in trace waterfalls.
- **PostgreSQL client spans & duration histogram (`internal/platform/database/otel.go`):** A GORM plugin registers `Before`/`After` callbacks across `create`, `query`, `update`, `delete`, `row`, and `raw`, emitting **both** `SpanKindClient` spans (`SELECT users`, `INSERT short_urls`, etc., with parameterized SQL) **and** the `db.client.operation.duration` histogram (`db.system.name="postgresql"`, `db.collection.name`, `db.operation.name`, `db.namespace`, `server.address`, `server.port`) so APM **Databases** tabs and trace waterfalls both populate.
- **Hardened outbound HTTP client telemetry (`HTTPDestinationChecker`):** Wraps the SSRF-hardened `http.Transport` (`Proxy: nil`, socket-level `net.Dialer.Control` blocking loopback/private/link-local/CGNAT/reserved IPs, max `5` redirects, `HEAD` first + `64 KiB` bounded `GET` fallback, `10s` total deadline) with `otelhttp.NewTransport`, emitting `SpanKindClient` spans, `http.client.request.duration` metrics, and outbound W3C `traceparent` headers.
- **Exception events & Errors Inbox (`observability.RecordError`):** On any `5xx` response in `middleware.HTTPError`, the client receives a generic `"Internal Server Error"` body while `RecordError` attaches an OpenTelemetry `"exception"` span event (`exception.type`, `exception.message`, `pkg/errors` `exception.stacktrace`, and redacted `errattr` attributes) and marks the span `codes.Error`.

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
  5. Calls `telemetry.Shutdown(shutdownCtx)` to flush buffered OpenTelemetry logs, metrics, and traces within the remaining shutdown deadline before Docker's `stop_grace_period` expires.
  6. Deferred cleanups close the PostgreSQL pool first and the Lumberjack file rotator last.

---

## Room for Improvement

1. **OpenTelemetry Collector sidecar & host/PostgreSQL receiver telemetry:**
   - Linko currently exports OTLP directly from the Go process (ideal for local dev and single-service deployments), which covers inside-the-process APM, Go runtime metrics, and client-side DB latency, but has no host disk/OS metrics or PostgreSQL internal stats (`pg_stat_statements`, lock contention, buffer cache hit ratio). Running an **OpenTelemetry Collector** (`hostmetrics` + `postgresql` receivers) alongside Linko offloads batching/retries from the app and illuminates server-side PostgreSQL health in your backend.

2. **`database/sql` connection pool gauges & domain KPI counters:**
   - Registering observable OpenTelemetry gauges over `sqlDB.Stats()` (`db.client.connections.usage`, `wait_count`, `wait_duration`) and custom counters (`linko.redirects.total`, `linko.bytes_saved.total`) on `MeterProvider` lets you alert on DB pool saturation before timeouts occur and track business KPIs alongside technical APM metrics.

3. **Tail-based trace sampling for high-throughput traffic:**
   - At high QPS, `GET /:shortCode` redirects dominate trace volume. Routing OTLP through an OpenTelemetry Collector with the `tailsampling` processor lets you retain **100%** of `5xx` error and slow (`> 250ms`) traces while sampling routine `302` redirects (e.g. `5%–10%`), cutting ingest costs dramatically without losing RED metric accuracy (because histograms are aggregated locally before sampling).

---

## Observability Ecosystem Mental Model (Learning Reference)

Observability tools often feel overlapping because some tools do **one layer** of the pipeline while SaaS platforms bundle **multiple layers** together. Separating every tool into **4 layers** clarifies their exact boundaries:

```mermaid
flowchart LR
    subgraph L1["Layer 1: In-App SDKs"]
        Slog["slog / zap (JSON Logs)"]
        OTelSDK["OpenTelemetry SDK (Linko's Current Setup)"]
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
    OTelSDK -.->|"Direct OTLP"| SaaS
    NRAgent -.->|"Direct HTTPS"| SaaS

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
| **1. In-App Instrumentation** *(Inside Go code)* | Measure request timing, errors, profiles, and logs inside your process | `slog`, `pprof`, **OpenTelemetry SDK (`otel`)**, `newrelic/go-agent` | Keep `slog` + `pprof`, and pick **one** tracing/metrics SDK (`otel` **or** a vendor agent — never both for the same spans). |
| **2. Collectors & Shippers** *(Sidecar or host daemon)* | Tail/receive telemetry, filter/redact/transform, and forward to storage | Filebeat, Fluent Bit, Vector, Logstash (**L** in ELK), Node Exporter, `newrelic-infra`, **OTel Collector** | Filebeat, Fluent Bit, Vector, and Logstash all ship logs — pick **one**. OTel Collector can route Traces + Metrics + Logs over OTLP to any backend. |
| **3. Storage Engines** *(Databases per signal)* | Store and index high-volume time-series numbers, trace spans, or log documents | **Metrics:** Prometheus; **Traces:** Jaeger, Grafana Tempo; **Logs:** Elasticsearch (**E** in ELK), Grafana Loki | Open-source tools typically use one specialized database per signal (except Elasticsearch, which indexes logs, traces, and metrics as documents). |
| **4. Visualization & Alerts** *(Dashboards & search UI)* | Query Layer 3 storage, render charts/waterfalls, and trigger alerts | **Grafana**, **Kibana** (**K** in ELK) | Grafana excels at metrics & multi-datasource dashboards; Kibana is purpose-built for Elasticsearch full-text search and Elastic APM. |

### The 3 Standard Stack Bundles Used in Industry

Because Linko's Layer 1 instrumentation is pure **OpenTelemetry (`otel`) + `slog` + `pprof`**, the exact same Go binary plugs into **any** of the three industry-standard stacks without changing a line of code:

1. **All-in-One SaaS via OTLP (New Relic / Datadog / Honeycomb):**
   - **You run:** Layer 1 (`slog` + `otel` + `pprof`), pointing `OTEL_EXPORTER_OTLP_ENDPOINT` directly at `https://otlp.nr-data.net` (or through an OTel Collector sidecar).
   - **Platform provides:** Layers 2 + 3 + 4 (Metrics DB + Traces DB + Logs DB + Dashboards + Errors Inbox + Alerting in a single UI).

2. **CNCF / LGTM Stack (Prometheus + Grafana + Loki + Tempo/Jaeger):**
   - **Layer 1:** `slog` (JSON) + OpenTelemetry SDK (`otel`)
   - **Layer 2:** OpenTelemetry Collector + Fluent Bit/Promtail + Node Exporter
   - **Layer 3:** Prometheus (metrics) + Loki (logs) + Jaeger or Tempo (traces)
   - **Layer 4:** **Grafana** as the single UI across all three databases

3. **ELK / Elastic Stack (Elasticsearch + Logstash/Filebeat + Kibana) or AWS ECS/CloudWatch:**
   - **Layer 1:** `slog` (JSON) + OpenTelemetry SDK (`otel`)
   - **Layer 2:** OpenTelemetry Collector / AWS Distro for OpenTelemetry (ADOT) + Filebeat / Fluent Bit / `awslogs`
   - **Layer 3 & 4:** **Elasticsearch + Kibana** (or **CloudWatch Logs + CloudWatch Metrics + AWS X-Ray**)

---

## Architecture Evolution Milestones (Git History Reference)

Linko evolved across **three distinct observability stages**, each preserved in git history so you can compare trade-offs side by side:

### Stage 1: Legacy Self-Hosted Multi-Container Stack (`legacy-self-hosted` / `414fe46`)

```mermaid
flowchart LR
    Client["Client / Browser"] -->|"HTTP Request"| Linko["Linko (Go + Fiber v3)"]

    subgraph LegacyApp["Stage 1: Self-Hosted Instrumentation"]
        Linko --> SlogLeg["slog (tint stderr + Lumberjack JSON file)"]
        Linko --> PromEP["GET /metrics (promhttp + http_requests_total)"]
        Linko --> OTelTraceOnly["OpenTelemetry TracerProvider (Traces Only)"]
        Linko --> PprofLeg["GET /debug/pprof/* (BasicAuth)"]
    end

    Prom["Prometheus (:9090)"] -->|"Scrape /metrics (1s)"| PromEP
    Prom -->|"Scrape host metrics"| NodeExp["Node Exporter (:9100)"]
    Grafana["Grafana (:3000)"] -->|"PromQL"| Prom
    OTelTraceOnly -->|"OTLP (:4318)"| Jaeger["Jaeger v2 (:16686 UI)"]
```

- **How it worked:** Ran 4 extra Docker containers (`prometheus`, `node-exporter`, `grafana`, `jaeger`) alongside Linko and Postgres, using Prometheus pull metrics (`/metrics`), OTel traces (`:16686`), and local-only `slog` files with no cross-signal correlation.

### Stage 2: Native Vendor Agent (`newrelic-go-agent` / `560eeba`)
- **How it worked:** Replaced the 4 local monitoring containers with `github.com/newrelic/go-agent/v3` (`newrelicmw`, `DatastoreSegment`, `ExternalSegment`, `txn.RecordLog`, `txn.NoticeError`), delivering turnkey APM, Databases, Logs in Context, and Errors Inbox in New Relic — at the cost of coupling Go packages directly to New Relic's proprietary SDK.

### Stage 3: Vendor-Neutral OpenTelemetry OTLP (`HEAD`)
- **Why we migrated here:** Replaced `newrelic/go-agent/v3` with standard `go.opentelemetry.io/otel` Traces, Metrics (`http.server.request.duration`, `db.client.operation.duration`, Go runtime), and Logs (`otellog`) over OTLP/HTTP — keeping **100% feature parity in New Relic** while decoupling the Go codebase completely from any single observability vendor.
