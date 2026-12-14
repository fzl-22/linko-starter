package database

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"

	"boot.dev/linko/internal/platform/observability"
)

const (
	otelSpanInstanceKey  = "otel:span"
	otelStartInstanceKey = "otel:start_time"
)

type otelPlugin struct {
	host     string
	port     string
	portInt  int
	dbName   string
	duration metric.Float64Histogram
}

func newOTelPlugin(dsn string) gorm.Plugin {
	host, port, dbName := parseDSNTarget(dsn)
	portInt, _ := strconv.Atoi(port)

	hist, _ := otel.Meter(observability.InstrumentationName).Float64Histogram(
		"db.client.operation.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duration of database client operations."),
	)

	return &otelPlugin{
		host:     host,
		port:     port,
		portInt:  portInt,
		dbName:   dbName,
		duration: hist,
	}
}

func (p *otelPlugin) Name() string {
	return "otel-postgres"
}

func (p *otelPlugin) Initialize(db *gorm.DB) error {
	type hookSpec struct {
		op       string
		register func() error
	}

	specs := []hookSpec{
		{
			op: "INSERT",
			register: func() error {
				if err := db.Callback().Create().Before("gorm:create").Register("otel:before_create", p.before); err != nil {
					return err
				}
				return db.Callback().Create().After("gorm:create").Register("otel:after_create", p.after("INSERT"))
			},
		},
		{
			op: "SELECT",
			register: func() error {
				if err := db.Callback().Query().Before("gorm:query").Register("otel:before_query", p.before); err != nil {
					return err
				}
				return db.Callback().Query().After("gorm:query").Register("otel:after_query", p.after("SELECT"))
			},
		},
		{
			op: "UPDATE",
			register: func() error {
				if err := db.Callback().Update().Before("gorm:update").Register("otel:before_update", p.before); err != nil {
					return err
				}
				return db.Callback().Update().After("gorm:update").Register("otel:after_update", p.after("UPDATE"))
			},
		},
		{
			op: "DELETE",
			register: func() error {
				if err := db.Callback().Delete().Before("gorm:delete").Register("otel:before_delete", p.before); err != nil {
					return err
				}
				return db.Callback().Delete().After("gorm:delete").Register("otel:after_delete", p.after("DELETE"))
			},
		},
		{
			op: "",
			register: func() error {
				if err := db.Callback().Row().Before("gorm:row").Register("otel:before_row", p.before); err != nil {
					return err
				}
				return db.Callback().Row().After("gorm:row").Register("otel:after_row", p.after(""))
			},
		},
		{
			op: "",
			register: func() error {
				if err := db.Callback().Raw().Before("gorm:raw").Register("otel:before_raw", p.before); err != nil {
					return err
				}
				return db.Callback().Raw().After("gorm:raw").Register("otel:after_raw", p.after(""))
			},
		},
	}

	for _, s := range specs {
		if err := s.register(); err != nil {
			return err
		}
	}
	return nil
}

func (p *otelPlugin) before(tx *gorm.DB) {
	if tx == nil || tx.Statement == nil || tx.Statement.Context == nil {
		return
	}
	tx.InstanceSet(otelStartInstanceKey, time.Now())

	ctx := tx.Statement.Context
	if !trace.SpanFromContext(ctx).IsRecording() {
		return
	}

	spanCtx, span := observability.StartSpan(
		ctx,
		"postgresql.query",
		trace.WithSpanKind(trace.SpanKindClient),
	)
	tx.Statement.Context = spanCtx
	tx.InstanceSet(otelSpanInstanceKey, span)
}

func (p *otelPlugin) after(defaultOp string) func(*gorm.DB) {
	return func(tx *gorm.DB) {
		if tx == nil || tx.Statement == nil || tx.Statement.Context == nil {
			return
		}

		startVal, hasStart := tx.InstanceGet(otelStartInstanceKey)
		if !hasStart {
			return
		}
		startTime, ok := startVal.(time.Time)
		if !ok {
			return
		}
		elapsed := time.Since(startTime).Seconds()

		rawSQL := tx.Statement.SQL.String()
		op := defaultOp
		if op == "" {
			op = sqlOperation(rawSQL)
		}
		table := tx.Statement.Table
		hasErr := tx.Error != nil && !errors.Is(tx.Error, gorm.ErrRecordNotFound)

		baseAttrs := make([]attribute.KeyValue, 0, 10)
		baseAttrs = append(baseAttrs,
			attribute.String("db.system.name", "postgresql"),
			attribute.String("db.system", "postgresql"),
			attribute.String("db.operation.name", op),
			attribute.String("db.operation", op),
		)
		if p.dbName != "" {
			baseAttrs = append(baseAttrs,
				attribute.String("db.namespace", p.dbName),
				attribute.String("db.name", p.dbName),
			)
		}
		if table != "" {
			baseAttrs = append(baseAttrs,
				attribute.String("db.collection.name", table),
				attribute.String("db.sql.table", table),
			)
		}
		if p.host != "" {
			baseAttrs = append(baseAttrs, attribute.String("server.address", p.host))
		}
		if p.portInt > 0 {
			baseAttrs = append(baseAttrs, attribute.Int("server.port", p.portInt))
		}
		if hasErr {
			baseAttrs = append(baseAttrs, attribute.String("error.type", fmt.Sprintf("%T", tx.Error)))
		}

		if p.duration != nil {
			p.duration.Record(tx.Statement.Context, elapsed, metric.WithAttributes(baseAttrs...))
		}

		spanVal, hasSpan := tx.InstanceGet(otelSpanInstanceKey)
		if !hasSpan {
			return
		}
		span, ok := spanVal.(trace.Span)
		if !ok {
			return
		}

		spanName := op
		if table != "" {
			spanName = op + " " + table
		}
		span.SetName(spanName)
		span.SetAttributes(baseAttrs...)
		if rawSQL != "" {
			span.SetAttributes(
				attribute.String("db.query.text", rawSQL),
				attribute.String("db.statement", rawSQL),
			)
		}
		if hasErr {
			span.RecordError(tx.Error)
			span.SetStatus(codes.Error, tx.Error.Error())
		}
		span.End()
	}
}

func parseDSNTarget(dsn string) (host, port, dbName string) {
	host = "localhost"
	port = "5432"

	trimmed := strings.TrimSpace(dsn)
	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		if u, err := url.Parse(trimmed); err == nil {
			if h := u.Hostname(); h != "" {
				host = h
			}
			if p := u.Port(); p != "" {
				port = p
			}
			dbName = strings.TrimPrefix(u.Path, "/")
			return host, port, dbName
		}
	}

	for field := range strings.FieldsSeq(trimmed) {
		k, v, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch strings.ToLower(k) {
		case "host":
			if h, p, err := net.SplitHostPort(v); err == nil {
				host, port = h, p
			} else if v != "" {
				host = v
			}
		case "port":
			if v != "" {
				port = v
			}
		case "dbname":
			dbName = v
		}
	}
	return host, port, dbName
}

func sqlOperation(rawSQL string) string {
	trimmed := strings.TrimSpace(rawSQL)
	if trimmed == "" {
		return "SELECT"
	}
	first, _, _ := strings.Cut(trimmed, " ")
	op := strings.ToUpper(strings.TrimSpace(first))
	if op == "" {
		return "SELECT"
	}
	return op
}
