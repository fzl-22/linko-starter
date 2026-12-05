package database

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/newrelic/go-agent/v3/newrelic"
	"gorm.io/gorm"
)

const nrSegmentStartKey = "newrelic:segment_start_time"

// newRelicPlugin instruments GORM queries as New Relic DatastoreSegments when a
// transaction is present in db.Statement.Context.
type newRelicPlugin struct {
	host   string
	port   string
	dbName string
}

func newNewRelicPlugin(dsn string) *newRelicPlugin {
	host, port, dbName := parseDSNTarget(dsn)
	return &newRelicPlugin{
		host:   host,
		port:   port,
		dbName: dbName,
	}
}

func (p *newRelicPlugin) Name() string {
	return "newrelic:postgres"
}

func (p *newRelicPlugin) Initialize(db *gorm.DB) error {
	registrations := []struct {
		hook      string
		defaultOp string
		register  func(beforeName string, beforeFn func(*gorm.DB), afterName string, afterFn func(*gorm.DB)) error
	}{
		{
			hook:      "gorm:create",
			defaultOp: "INSERT",
			register: func(beforeName string, beforeFn func(*gorm.DB), afterName string, afterFn func(*gorm.DB)) error {
				if err := db.Callback().Create().Before("gorm:create").Register(beforeName, beforeFn); err != nil {
					return err
				}
				return db.Callback().Create().After("gorm:create").Register(afterName, afterFn)
			},
		},
		{
			hook:      "gorm:query",
			defaultOp: "SELECT",
			register: func(beforeName string, beforeFn func(*gorm.DB), afterName string, afterFn func(*gorm.DB)) error {
				if err := db.Callback().Query().Before("gorm:query").Register(beforeName, beforeFn); err != nil {
					return err
				}
				return db.Callback().Query().After("gorm:query").Register(afterName, afterFn)
			},
		},
		{
			hook:      "gorm:update",
			defaultOp: "UPDATE",
			register: func(beforeName string, beforeFn func(*gorm.DB), afterName string, afterFn func(*gorm.DB)) error {
				if err := db.Callback().Update().Before("gorm:update").Register(beforeName, beforeFn); err != nil {
					return err
				}
				return db.Callback().Update().After("gorm:update").Register(afterName, afterFn)
			},
		},
		{
			hook:      "gorm:delete",
			defaultOp: "DELETE",
			register: func(beforeName string, beforeFn func(*gorm.DB), afterName string, afterFn func(*gorm.DB)) error {
				if err := db.Callback().Delete().Before("gorm:delete").Register(beforeName, beforeFn); err != nil {
					return err
				}
				return db.Callback().Delete().After("gorm:delete").Register(afterName, afterFn)
			},
		},
		{
			hook:      "gorm:row",
			defaultOp: "",
			register: func(beforeName string, beforeFn func(*gorm.DB), afterName string, afterFn func(*gorm.DB)) error {
				if err := db.Callback().Row().Before("gorm:row").Register(beforeName, beforeFn); err != nil {
					return err
				}
				return db.Callback().Row().After("gorm:row").Register(afterName, afterFn)
			},
		},
		{
			hook:      "gorm:raw",
			defaultOp: "",
			register: func(beforeName string, beforeFn func(*gorm.DB), afterName string, afterFn func(*gorm.DB)) error {
				if err := db.Callback().Raw().Before("gorm:raw").Register(beforeName, beforeFn); err != nil {
					return err
				}
				return db.Callback().Raw().After("gorm:raw").Register(afterName, afterFn)
			},
		},
	}

	for _, r := range registrations {
		beforeName := "newrelic:before_" + strings.TrimPrefix(r.hook, "gorm:")
		afterName := "newrelic:after_" + strings.TrimPrefix(r.hook, "gorm:")
		if err := r.register(beforeName, p.before, afterName, p.after(r.defaultOp)); err != nil {
			return fmt.Errorf("register %s callback: %w", r.hook, err)
		}
	}

	return nil
}

func (p *newRelicPlugin) before(tx *gorm.DB) {
	if tx == nil || tx.Statement == nil || tx.Statement.Context == nil {
		return
	}
	txn := newrelic.FromContext(tx.Statement.Context)
	if txn == nil {
		return
	}
	tx.InstanceSet(nrSegmentStartKey, txn.StartSegmentNow())
}

func (p *newRelicPlugin) after(defaultOp string) func(*gorm.DB) {
	return func(tx *gorm.DB) {
		if tx == nil || tx.Statement == nil {
			return
		}
		val, ok := tx.InstanceGet(nrSegmentStartKey)
		if !ok {
			return
		}
		startTime, ok := val.(newrelic.SegmentStartTime)
		if !ok {
			return
		}

		sqlQuery := tx.Statement.SQL.String()
		op := defaultOp
		if op == "" {
			op = sqlOperation(sqlQuery)
		}

		seg := newrelic.DatastoreSegment{
			StartTime:          startTime,
			Product:            newrelic.DatastorePostgres,
			Collection:         tx.Statement.Table,
			Operation:          op,
			ParameterizedQuery: sqlQuery,
			Host:               p.host,
			PortPathOrID:       p.port,
			DatabaseName:       p.dbName,
		}
		seg.End()
	}
}

func sqlOperation(query string) string {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return "SELECT"
	}
	first, _, _ := strings.Cut(trimmed, " ")
	return strings.ToUpper(first)
}

func parseDSNTarget(dsn string) (host, port, dbName string) {
	trimmed := strings.TrimSpace(dsn)
	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		if u, err := url.Parse(trimmed); err == nil {
			host = u.Hostname()
			port = u.Port()
			if port == "" && host != "" {
				port = "5432"
			}
			dbName = strings.TrimPrefix(u.Path, "/")
			return host, port, dbName
		}
	}

	for _, f := range strings.Fields(trimmed) {
		k, v, ok := strings.Cut(f, "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch strings.ToLower(k) {
		case "host":
			host = v
		case "port":
			port = v
		case "dbname":
			dbName = v
		}
	}
	if port == "" && host != "" {
		port = "5432"
	}
	return host, port, dbName
}
