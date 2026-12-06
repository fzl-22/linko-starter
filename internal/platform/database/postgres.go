package database

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type Config struct {
	DSN             string
	SSLEnabled      bool
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

func NewPostgresDB(ctx context.Context, cfg Config) (*gorm.DB, func() error, error) {
	dsn := ApplySSLMode(cfg.DSN, cfg.SSLEnabled)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger:         gormlogger.Default.LogMode(gormlogger.Silent),
		TranslateError: true,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("open postgres connection: %w", err)
	}

	if err := db.Use(newNewRelicPlugin(dsn)); err != nil {
		return nil, nil, fmt.Errorf("register new relic gorm plugin: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, fmt.Errorf("get underlying sql.DB: %w", err)
	}

	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := sqlDB.PingContext(pingCtx); err != nil {
		_ = sqlDB.Close()
		return nil, nil, fmt.Errorf("ping postgres: %w", err)
	}

	return db, sqlDB.Close, nil
}

// Ping verifies live connectivity to the underlying sql.DB pool.
func Ping(ctx context.Context, db *gorm.DB) error {
	if db == nil {
		return errors.New("database is nil")
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get sql.DB: %w", err)
	}
	return sqlDB.PingContext(ctx)
}

// ApplySSLMode enforces sslmode on a PostgreSQL DSN based on sslEnabled.
// When sslEnabled is false, sslmode=disable is set. When true, sslmode=require
// is set unless a stricter mode (verify-ca or verify-full) is already specified.
func ApplySSLMode(dsn string, sslEnabled bool) string {
	trimmed := strings.TrimSpace(dsn)
	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		u, err := url.Parse(trimmed)
		if err == nil {
			q := u.Query()
			current := strings.ToLower(strings.TrimSpace(q.Get("sslmode")))
			if !sslEnabled {
				q.Set("sslmode", "disable")
			} else if current != "verify-ca" && current != "verify-full" {
				q.Set("sslmode", "require")
			}
			u.RawQuery = q.Encode()
			return u.String()
		}
	}

	// Fallback for libpq keyword=value DSNs.
	fields := strings.Fields(trimmed)
	filtered := make([]string, 0, len(fields)+1)
	var existingMode string
	for _, f := range fields {
		if k, v, ok := strings.Cut(f, "="); ok && strings.EqualFold(k, "sslmode") {
			existingMode = strings.ToLower(strings.Trim(v, `"'`))
			continue
		}
		filtered = append(filtered, f)
	}

	targetMode := "disable"
	if sslEnabled {
		if existingMode == "verify-ca" || existingMode == "verify-full" {
			targetMode = existingMode
		} else {
			targetMode = "require"
		}
	}
	filtered = append(filtered, "sslmode="+targetMode)
	return strings.Join(filtered, " ")
}
