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
