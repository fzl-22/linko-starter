package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clearConfigEnv(t *testing.T) {
	t.Helper()
	t.Setenv("CONFIG_FILE", filepath.Join(t.TempDir(), "nonexistent.env"))
	t.Setenv("PORT", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DB_SSL_ENABLED", "")
	t.Setenv("DB_MAX_OPEN_CONNS", "")
	t.Setenv("DB_MAX_IDLE_CONNS", "")
	t.Setenv("DB_CONN_MAX_LIFETIME", "")
	t.Setenv("SHUTDOWN_TIMEOUT", "")
	t.Setenv("NEW_RELIC_LICENSE_KEY", "")
	t.Setenv("NEW_RELIC_APP_NAME", "")
	t.Setenv("ENV", "")
	t.Setenv("LINKO_LOG_FILE", "")
	t.Setenv("AUTO_MIGRATE", "")
}

func TestLoadDefaultsEnvAndFlags(t *testing.T) {
	clearConfigEnv(t)

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil) error = %v", err)
	}
	if cfg.Port != 8899 {
		t.Errorf("Port = %d, want 8899", cfg.Port)
	}
	if cfg.DatabaseDSN != DefaultDatabaseDSN {
		t.Errorf("DatabaseDSN = %q, want %q", cfg.DatabaseDSN, DefaultDatabaseDSN)
	}
	if cfg.DBSSLEnabled {
		t.Errorf("DBSSLEnabled = true, want false by default")
	}
	if cfg.DBMaxOpenConns != 25 {
		t.Errorf("DBMaxOpenConns = %d, want 25", cfg.DBMaxOpenConns)
	}
	if cfg.DBMaxIdleConns != 10 {
		t.Errorf("DBMaxIdleConns = %d, want 10", cfg.DBMaxIdleConns)
	}
	if cfg.DBConnMaxLifetime != 5*time.Minute {
		t.Errorf("DBConnMaxLifetime = %s, want 5m", cfg.DBConnMaxLifetime)
	}
	if cfg.ShutdownTimeout != DefaultShutdownTimeout {
		t.Errorf("ShutdownTimeout = %s, want %s", cfg.ShutdownTimeout, DefaultShutdownTimeout)
	}
	if cfg.NewRelicLicenseKey != "" {
		t.Errorf("NewRelicLicenseKey = %q, want empty by default", cfg.NewRelicLicenseKey)
	}
	if cfg.NewRelicAppName != DefaultNewRelicAppName {
		t.Errorf("NewRelicAppName = %q, want %q", cfg.NewRelicAppName, DefaultNewRelicAppName)
	}
	if cfg.Env != "development" {
		t.Errorf("Env = %q, want development", cfg.Env)
	}
	if !cfg.AutoMigrate {
		t.Errorf("AutoMigrate = false, want true")
	}

	// Environment variables override defaults, and CLI flags override environment variables.
	t.Setenv("PORT", "9091")
	t.Setenv("ENV", "production")
	t.Setenv("AUTO_MIGRATE", "false")
	t.Setenv("LINKO_LOG_FILE", "linko.log")
	t.Setenv("DB_SSL_ENABLED", "true")
	t.Setenv("DB_MAX_OPEN_CONNS", "50")
	t.Setenv("DB_MAX_IDLE_CONNS", "20")
	t.Setenv("DB_CONN_MAX_LIFETIME", "15m")
	t.Setenv("SHUTDOWN_TIMEOUT", "8s")
	t.Setenv("NEW_RELIC_LICENSE_KEY", "nr-license-abc")
	t.Setenv("NEW_RELIC_APP_NAME", "linko-api")

	cfgEnv, err := Load([]string{"-port", "7777"})
	if err != nil {
		t.Fatalf("Load(-port 7777) error = %v", err)
	}
	if cfgEnv.Port != 7777 {
		t.Errorf("flag override Port = %d, want 7777", cfgEnv.Port)
	}
	if cfgEnv.Env != "production" {
		t.Errorf("Env = %q, want production", cfgEnv.Env)
	}
	if cfgEnv.AutoMigrate {
		t.Errorf("AutoMigrate = true, want false")
	}
	if cfgEnv.LogFile != "linko.log" {
		t.Errorf("LogFile = %q, want linko.log", cfgEnv.LogFile)
	}
	if !cfgEnv.DBSSLEnabled {
		t.Errorf("DBSSLEnabled = false, want true")
	}
	if cfgEnv.DBMaxOpenConns != 50 {
		t.Errorf("DBMaxOpenConns = %d, want 50", cfgEnv.DBMaxOpenConns)
	}
	if cfgEnv.DBMaxIdleConns != 20 {
		t.Errorf("DBMaxIdleConns = %d, want 20", cfgEnv.DBMaxIdleConns)
	}
	if cfgEnv.DBConnMaxLifetime != 15*time.Minute {
		t.Errorf("DBConnMaxLifetime = %s, want 15m", cfgEnv.DBConnMaxLifetime)
	}
	if cfgEnv.ShutdownTimeout != 8*time.Second {
		t.Errorf("ShutdownTimeout = %s, want 8s", cfgEnv.ShutdownTimeout)
	}
	if cfgEnv.NewRelicLicenseKey != "nr-license-abc" {
		t.Errorf("NewRelicLicenseKey = %q, want nr-license-abc", cfgEnv.NewRelicLicenseKey)
	}
	if cfgEnv.NewRelicAppName != "linko-api" {
		t.Errorf("NewRelicAppName = %q, want linko-api", cfgEnv.NewRelicAppName)
	}
}

func TestLoadDotEnvFile(t *testing.T) {
	clearConfigEnv(t)

	envFile := filepath.Join(t.TempDir(), ".env")
	content := "PORT=9123\nENV=staging\nAUTO_MIGRATE=false\nDB_SSL_ENABLED=true\nDB_MAX_OPEN_CONNS=40\nDB_MAX_IDLE_CONNS=15\nDB_CONN_MAX_LIFETIME=10m\n"
	if err := os.WriteFile(envFile, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp .env: %v", err)
	}
	t.Setenv("CONFIG_FILE", envFile)

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(.env) error = %v", err)
	}
	if cfg.Port != 9123 {
		t.Errorf("Port = %d, want 9123", cfg.Port)
	}
	if cfg.Env != "staging" {
		t.Errorf("Env = %q, want staging", cfg.Env)
	}
	if cfg.AutoMigrate {
		t.Errorf("AutoMigrate = true, want false")
	}
	if !cfg.DBSSLEnabled {
		t.Errorf("DBSSLEnabled = false, want true")
	}
	if cfg.DBMaxOpenConns != 40 || cfg.DBMaxIdleConns != 15 || cfg.DBConnMaxLifetime != 10*time.Minute {
		t.Errorf("unexpected DB pool config: %+v", cfg)
	}
}

func TestConfigSanitization(t *testing.T) {
	clearConfigEnv(t)

	t.Setenv("ENV", "  PROD  ")
	t.Setenv("LINKO_LOG_FILE", "  ./logs//app.log  ")

	cfg, err := Load([]string{"--dsn", "  " + DefaultDatabaseDSN + "  "})
	if err != nil {
		t.Fatalf("Load() unexpected error = %v", err)
	}
	if cfg.Env != "production" {
		t.Errorf("Env = %q, want %q", cfg.Env, "production")
	}
	if cfg.DatabaseDSN != DefaultDatabaseDSN {
		t.Errorf("DatabaseDSN = %q, want trimmed %q", cfg.DatabaseDSN, DefaultDatabaseDSN)
	}
	wantLogFile := filepath.Join("logs", "app.log")
	if cfg.LogFile != wantLogFile {
		t.Errorf("LogFile = %q, want cleaned %q", cfg.LogFile, wantLogFile)
	}
}

func TestConfigValidationErrors(t *testing.T) {
	existingDir := t.TempDir()

	tests := []struct {
		name        string
		env         map[string]string
		args        []string
		wantErrSub  string
		forbidInErr string
	}{
		{
			name:       "port below range",
			args:       []string{"--port", "0"},
			wantErrSub: "port must be between 1 and 65535",
		},
		{
			name:       "port above range",
			args:       []string{"--port", "70000"},
			wantErrSub: "port must be between 1 and 65535",
		},
		{
			name:       "non-numeric port env",
			env:        map[string]string{"PORT": "abc"},
			wantErrSub: "unmarshal config",
		},
		{
			name:       "invalid env name",
			env:        map[string]string{"ENV": "mars"},
			wantErrSub: "env must be one of",
		},
		{
			name:       "empty dsn via flag",
			args:       []string{"--dsn", "   "},
			wantErrSub: "database DSN must not be empty",
		},
		{
			name:        "malformed dsn redacts password",
			args:        []string{"--dsn", "postgres://linko:superSecretPass@localhost:invalidport/linko"},
			wantErrSub:  "database DSN is invalid",
			forbidInErr: "superSecretPass",
		},
		{
			name:       "dsn missing database name",
			args:       []string{"--dsn", "host=localhost user=linko dbname=''"},
			wantErrSub: "database DSN must specify a database name",
		},
		{
			name:       "db max open conns < 1",
			env:        map[string]string{"DB_MAX_OPEN_CONNS": "0"},
			wantErrSub: "DB_MAX_OPEN_CONNS must be >= 1",
		},
		{
			name:       "db max idle conns > max open conns",
			env:        map[string]string{"DB_MAX_OPEN_CONNS": "10", "DB_MAX_IDLE_CONNS": "15"},
			wantErrSub: "DB_MAX_IDLE_CONNS (15) must not exceed DB_MAX_OPEN_CONNS (10)",
		},
		{
			name:       "db conn max lifetime <= 0",
			env:        map[string]string{"DB_CONN_MAX_LIFETIME": "0s"},
			wantErrSub: "DB_CONN_MAX_LIFETIME must be > 0",
		},
		{
			name:       "shutdown timeout <= 0",
			env:        map[string]string{"SHUTDOWN_TIMEOUT": "0s"},
			wantErrSub: "SHUTDOWN_TIMEOUT must be > 0",
		},
		{
			name:       "log file points to existing directory",
			env:        map[string]string{"LINKO_LOG_FILE": existingDir},
			wantErrSub: "points to an existing directory",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clearConfigEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}

			_, err := Load(tc.args)
			if err == nil {
				t.Fatalf("expected validation error containing %q, got nil", tc.wantErrSub)
			}
			if !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantErrSub)
			}
			if tc.forbidInErr != "" && strings.Contains(err.Error(), tc.forbidInErr) {
				t.Errorf("error leaked secret %q: %v", tc.forbidInErr, err)
			}
		})
	}
}
