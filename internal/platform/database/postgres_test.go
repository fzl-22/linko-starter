package database

import (
	"strings"
	"testing"
)

func TestApplySSLMode(t *testing.T) {
	tests := []struct {
		name       string
		dsn        string
		sslEnabled bool
		wantSub    string
	}{
		{
			name:       "uri default ssl disabled",
			dsn:        "postgres://linko:linko@localhost:5432/linko",
			sslEnabled: false,
			wantSub:    "sslmode=disable",
		},
		{
			name:       "uri overrides require when ssl disabled",
			dsn:        "postgres://linko:linko@localhost:5432/linko?sslmode=require",
			sslEnabled: false,
			wantSub:    "sslmode=disable",
		},
		{
			name:       "uri upgrades disable to require when ssl enabled",
			dsn:        "postgres://linko:linko@localhost:5432/linko?sslmode=disable",
			sslEnabled: true,
			wantSub:    "sslmode=require",
		},
		{
			name:       "uri preserves verify-full when ssl enabled",
			dsn:        "postgres://linko:linko@localhost:5432/linko?sslmode=verify-full",
			sslEnabled: true,
			wantSub:    "sslmode=verify-full",
		},
		{
			name:       "keyval sets disable when ssl disabled",
			dsn:        "host=localhost port=5432 user=linko dbname=linko",
			sslEnabled: false,
			wantSub:    "sslmode=disable",
		},
		{
			name:       "keyval sets require when ssl enabled",
			dsn:        "host=localhost port=5432 user=linko dbname=linko sslmode=disable",
			sslEnabled: true,
			wantSub:    "sslmode=require",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ApplySSLMode(tc.dsn, tc.sslEnabled)
			if !strings.Contains(got, tc.wantSub) {
				t.Errorf("ApplySSLMode(%q, %v) = %q, want substring %q", tc.dsn, tc.sslEnabled, got, tc.wantSub)
			}
		})
	}
}

func TestParseDSNTargetAndSQLOperation(t *testing.T) {
	tests := []struct {
		name     string
		dsn      string
		wantHost string
		wantPort string
		wantDB   string
	}{
		{
			name:     "url dsn with port",
			dsn:      "postgres://linko:linko@db.internal:5433/linko_prod?sslmode=require",
			wantHost: "db.internal",
			wantPort: "5433",
			wantDB:   "linko_prod",
		},
		{
			name:     "url dsn default port",
			dsn:      "postgres://linko:linko@localhost/linko",
			wantHost: "localhost",
			wantPort: "5432",
			wantDB:   "linko",
		},
		{
			name:     "keyval dsn",
			dsn:      "host=pg.local port=5434 user=linko dbname=appdb sslmode=disable",
			wantHost: "pg.local",
			wantPort: "5434",
			wantDB:   "appdb",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			host, port, dbName := parseDSNTarget(tc.dsn)
			if host != tc.wantHost || port != tc.wantPort || dbName != tc.wantDB {
				t.Errorf("parseDSNTarget(%q) = (%q, %q, %q), want (%q, %q, %q)",
					tc.dsn, host, port, dbName, tc.wantHost, tc.wantPort, tc.wantDB)
			}
		})
	}

	if op := sqlOperation("  select COUNT(*) FROM redirect_events"); op != "SELECT" {
		t.Errorf("sqlOperation(select) = %q, want SELECT", op)
	}
	if op := sqlOperation(""); op != "SELECT" {
		t.Errorf("sqlOperation(empty) = %q, want SELECT", op)
	}
}
