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
	t.Setenv("DB_USER", "")
	t.Setenv("DB_PASSWORD", "")
	t.Setenv("DB_HOST", "")
	t.Setenv("DB_PORT", "")
	t.Setenv("DB_NAME", "")
	t.Setenv("DB_SSL_ENABLED", "")
	t.Setenv("DB_MAX_OPEN_CONNS", "")
	t.Setenv("DB_MAX_IDLE_CONNS", "")
	t.Setenv("DB_CONN_MAX_LIFETIME", "")
	t.Setenv("SHUTDOWN_TIMEOUT", "")
	t.Setenv("SHUTDOWN_DRAIN_DELAY", "")
	t.Setenv("SHUTDOWN_DRAIN_DELAY", "")
	t.Setenv("OTEL_SERVICE_NAME", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "")
	t.Setenv("OTEL_LOG_FORWARDING_ENABLED", "")
	t.Setenv("OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE", "")
	t.Setenv("ENV", "")
	t.Setenv("LOG_LEVEL", "")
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
	if cfg.DBUser != DefaultDBUser {
		t.Errorf("DBUser = %q, want %q", cfg.DBUser, DefaultDBUser)
	}
	if cfg.DBPassword != DefaultDBPassword {
		t.Errorf("DBPassword = %q, want %q", cfg.DBPassword, DefaultDBPassword)
	}
	if cfg.DBHost != DefaultDBHost {
		t.Errorf("DBHost = %q, want %q", cfg.DBHost, DefaultDBHost)
	}
	if cfg.DBPort != DefaultDBPort {
		t.Errorf("DBPort = %d, want %d", cfg.DBPort, DefaultDBPort)
	}
	if cfg.DBName != DefaultDBName {
		t.Errorf("DBName = %q, want %q", cfg.DBName, DefaultDBName)
	}
	if got := cfg.DatabaseURL(); got != "postgres://linko:linko@localhost:5432/linko" {
		t.Errorf("DatabaseURL() = %q, want %q", got, "postgres://linko:linko@localhost:5432/linko")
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
	if cfg.ShutdownDrainDelay != DefaultShutdownDrainDelay {
		t.Errorf("ShutdownDrainDelay = %s, want %s", cfg.ShutdownDrainDelay, DefaultShutdownDrainDelay)
	}
	if cfg.ShutdownDrainDelay != DefaultShutdownDrainDelay {
		t.Errorf("ShutdownDrainDelay = %s, want %s", cfg.ShutdownDrainDelay, DefaultShutdownDrainDelay)
	}
	if cfg.OTELServiceName != DefaultOTELServiceName {
		t.Errorf("OTELServiceName = %q, want %q", cfg.OTELServiceName, DefaultOTELServiceName)
	}
	if cfg.OTELExporterOTLPEndpoint != "" {
		t.Errorf("OTELExporterOTLPEndpoint = %q, want empty by default", cfg.OTELExporterOTLPEndpoint)
	}
	if cfg.OTELExporterOTLPHeaders != "" {
		t.Errorf("OTELExporterOTLPHeaders = %q, want empty by default", cfg.OTELExporterOTLPHeaders)
	}
	if !cfg.OTELLogForwardingEnabled {
		t.Errorf("OTELLogForwardingEnabled = false, want true by default")
	}
	if got := cfg.EffectiveOTELMetricsTemporality(); got != TemporalityCumulative {
		t.Errorf("EffectiveOTELMetricsTemporality() = %q, want %q by default", got, TemporalityCumulative)
	}
	if cfg.Env != "development" {
		t.Errorf("Env = %q, want development", cfg.Env)
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q, want debug in development", cfg.LogLevel)
	}
	if !cfg.AutoMigrate {
		t.Errorf("AutoMigrate = false, want true")
	}

	// Environment variables override defaults, and CLI flags override environment variables.
	t.Setenv("PORT", "9091")
	t.Setenv("ENV", "production")
	t.Setenv("AUTO_MIGRATE", "false")
	t.Setenv("LINKO_LOG_FILE", "linko.log")
	t.Setenv("DB_USER", "admin")
	t.Setenv("DB_PASSWORD", "s3cret")
	t.Setenv("DB_HOST", "db.example.com")
	t.Setenv("DB_PORT", "5433")
	t.Setenv("DB_NAME", "linko_prod")
	t.Setenv("DB_SSL_ENABLED", "true")
	t.Setenv("DB_MAX_OPEN_CONNS", "50")
	t.Setenv("DB_MAX_IDLE_CONNS", "20")
	t.Setenv("DB_CONN_MAX_LIFETIME", "15m")
	t.Setenv("SHUTDOWN_TIMEOUT", "8s")
	t.Setenv("SHUTDOWN_DRAIN_DELAY", "3s")
	t.Setenv("SHUTDOWN_DRAIN_DELAY", "3s")
	t.Setenv("OTEL_SERVICE_NAME", "linko-api")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "https://otlp.nr-data.net")
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "api-key=0123456789abcdef0123456789abcdef01234567,x-env=prod%20us")
	t.Setenv("OTEL_LOG_FORWARDING_ENABLED", "false")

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
	if cfgEnv.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want info default when ENV=production", cfgEnv.LogLevel)
	}
	if cfgEnv.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want info default when ENV=production", cfgEnv.LogLevel)
	}
	if cfgEnv.OTELServiceName != "linko-api" {
		t.Errorf("OTELServiceName = %q, want linko-api", cfgEnv.OTELServiceName)
	}
	if cfgEnv.OTELExporterOTLPEndpoint != "https://otlp.nr-data.net" {
		t.Errorf("OTELExporterOTLPEndpoint = %q, want https://otlp.nr-data.net", cfgEnv.OTELExporterOTLPEndpoint)
	}
	if got := cfgEnv.EffectiveOTELMetricsTemporality(); got != TemporalityDelta {
		t.Errorf("EffectiveOTELMetricsTemporality(nr-data.net) = %q, want delta", got)
	}
	headers, err := cfgEnv.OTLPHeadersMap()
	if err != nil {
		t.Fatalf("OTLPHeadersMap() error = %v", err)
	}
	if headers["api-key"] != "0123456789abcdef0123456789abcdef01234567" || headers["x-env"] != "prod us" {
		t.Errorf("unexpected OTLPHeadersMap(): %v", headers)
	}
	if cfgEnv.OTELLogForwardingEnabled {
		t.Errorf("OTELLogForwardingEnabled = true, want false from env")
	}
}

func TestLoadDotEnvFile(t *testing.T) {
	clearConfigEnv(t)

	envFile := filepath.Join(t.TempDir(), ".env")
	content := "# Server\nPORT=9123\n\n# Database\nDB_USER=admin\nDB_HOST=db.local\nDB_PORT=5544\nDB_NAME=linko_test\nDB_SSL_ENABLED=true\nDB_MAX_OPEN_CONNS=40\nDB_MAX_IDLE_CONNS=15\nDB_CONN_MAX_LIFETIME=10m\n\n# Runtime\nENV=staging\nLOG_LEVEL=warn\nLOG_LEVEL=warn\nAUTO_MIGRATE=false\n"
	if err := os.WriteFile(envFile, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp .env: %v", err)
	}
	t.Setenv("CONFIG_FILE", envFile)

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(.env) error = %v", err)
	}
	if cfg.Port != 9123 || cfg.Env != "staging" || cfg.LogLevel != "warn" || cfg.AutoMigrate {
		t.Errorf("unexpected loaded .env config: %+v", cfg)
	}
}

func TestDatabaseURL(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantURL string
	}{
		{
			name:    "defaults",
			cfg:     Config{DBUser: "linko", DBPassword: "linko", DBHost: "localhost", DBPort: 5432, DBName: "linko"},
			wantURL: "postgres://linko:linko@localhost:5432/linko",
		},
		{
			name:    "no password omits credentials separator",
			cfg:     Config{DBUser: "linko", DBHost: "localhost", DBPort: 5432, DBName: "linko"},
			wantURL: "postgres://linko@localhost:5432/linko",
		},
		{
			name:    "special characters in password are escaped",
			cfg:     Config{DBUser: "linko", DBPassword: "p@ss:w/rd?x&y=z", DBHost: "localhost", DBPort: 5432, DBName: "linko"},
			wantURL: "postgres://linko:p%40ss%3Aw%2Frd%3Fx&y=z@localhost:5432/linko",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.DatabaseURL(); got != tc.wantURL {
				t.Errorf("DatabaseURL() = %q, want %q", got, tc.wantURL)
			}
		})
	}
}

func TestConfigSanitization(t *testing.T) {
	clearConfigEnv(t)

	t.Setenv("ENV", "  PROD  ")
	t.Setenv("LOG_LEVEL", "  WARNING  ")
	t.Setenv("LINKO_LOG_FILE", "  ./logs//app.log  ")
	t.Setenv("OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE", "  DELTA  ")

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load() unexpected error = %v", err)
	}
	if cfg.Env != "production" {
		t.Errorf("Env = %q, want %q", cfg.Env, "production")
	}
	if cfg.LogLevel != "warn" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "warn")
	}
	if cfg.LogLevel != "warn" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "warn")
	}
	if cfg.OTELMetricsTemporality != "delta" {
		t.Errorf("OTELMetricsTemporality = %q, want delta", cfg.OTELMetricsTemporality)
	}
	wantLogFile := filepath.Join("logs", "app.log")
	if cfg.LogFile != wantLogFile {
		t.Errorf("LogFile = %q, want cleaned %q", cfg.LogFile, wantLogFile)
	}
}

func TestConfigValidationErrors(t *testing.T) {
	existingDir := t.TempDir()

	tests := []struct {
		name       string
		env        map[string]string
		args       []string
		wantErrSub string
	}{
		{
			name:       "port below range",
			args:       []string{"--port", "0"},
			wantErrSub: "port must be between 1 and 65535",
		},
		{
			name:       "invalid env name",
			env:        map[string]string{"ENV": "mars"},
			wantErrSub: "env must be one of",
		},
		{
			name:       "invalid log level",
			env:        map[string]string{"LOG_LEVEL": "verbose"},
			wantErrSub: "LOG_LEVEL must be one of",
		},
		{
			name:       "empty db host",
			env:        map[string]string{"DB_HOST": "   "},
			wantErrSub: "DB_HOST must not be empty",
		},
		{
			name:       "shutdown drain delay >= shutdown timeout",
			env:        map[string]string{"SHUTDOWN_TIMEOUT": "5s", "SHUTDOWN_DRAIN_DELAY": "5s"},
			wantErrSub: "SHUTDOWN_DRAIN_DELAY (5s) must be less than SHUTDOWN_TIMEOUT (5s)",
		},
		{
			name:       "otel endpoint missing scheme",
			env:        map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "otlp.nr-data.net"},
			wantErrSub: "OTEL_EXPORTER_OTLP_ENDPOINT must be a valid http:// or https:// URL",
		},
		{
			name:       "otel headers malformed pair",
			env:        map[string]string{"OTEL_EXPORTER_OTLP_HEADERS": "api-key-without-equals"},
			wantErrSub: "OTEL_EXPORTER_OTLP_HEADERS entry",
		},
		{
			name:       "otel temporality invalid",
			env:        map[string]string{"OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE": "lowmemory"},
			wantErrSub: "OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE must be",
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
		})
	}
}
