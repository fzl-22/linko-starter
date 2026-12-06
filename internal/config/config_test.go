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
	t.Setenv("NEW_RELIC_LICENSE_KEY", "")
	t.Setenv("NEW_RELIC_APP_NAME", "")
	t.Setenv("NEW_RELIC_APP_LOG_FORWARDING_ENABLED", "")
	t.Setenv("NEW_RELIC_AI_MONITORING_ENABLED", "")
	t.Setenv("NEW_RELIC_CUSTOM_INSIGHTS_EVENTS_MAX_SAMPLES_STORED", "")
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
	if cfg.NewRelicLicenseKey != "" {
		t.Errorf("NewRelicLicenseKey = %q, want empty by default", cfg.NewRelicLicenseKey)
	}
	if cfg.NewRelicAppName != DefaultNewRelicAppName {
		t.Errorf("NewRelicAppName = %q, want %q", cfg.NewRelicAppName, DefaultNewRelicAppName)
	}
	if !cfg.NewRelicAppLogForwardingEnabled {
		t.Errorf("NewRelicAppLogForwardingEnabled = false, want true by default")
	}
	if cfg.NewRelicAIMonitoringEnabled {
		t.Errorf("NewRelicAIMonitoringEnabled = true, want false by default")
	}
	if cfg.NewRelicCustomInsightsEventsMaxSamplesStored != DefaultNewRelicCustomInsightsEventsMaxSamplesStored {
		t.Errorf("NewRelicCustomInsightsEventsMaxSamplesStored = %d, want %d", cfg.NewRelicCustomInsightsEventsMaxSamplesStored, DefaultNewRelicCustomInsightsEventsMaxSamplesStored)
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
	const testNRLicenseKey = "0123456789abcdef0123456789abcdef01234567"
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
	t.Setenv("NEW_RELIC_LICENSE_KEY", testNRLicenseKey)
	t.Setenv("NEW_RELIC_APP_NAME", "linko-api")
	t.Setenv("NEW_RELIC_APP_LOG_FORWARDING_ENABLED", "false")
	t.Setenv("NEW_RELIC_AI_MONITORING_ENABLED", "true")
	t.Setenv("NEW_RELIC_CUSTOM_INSIGHTS_EVENTS_MAX_SAMPLES_STORED", "50000")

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
	if cfgEnv.AutoMigrate {
		t.Errorf("AutoMigrate = true, want false")
	}
	if cfgEnv.LogFile != "linko.log" {
		t.Errorf("LogFile = %q, want linko.log", cfgEnv.LogFile)
	}
	if !cfgEnv.DBSSLEnabled {
		t.Errorf("DBSSLEnabled = false, want true")
	}
	if cfgEnv.DBUser != "admin" {
		t.Errorf("DBUser = %q, want admin", cfgEnv.DBUser)
	}
	if cfgEnv.DBPassword != "s3cret" {
		t.Errorf("DBPassword = %q, want s3cret", cfgEnv.DBPassword)
	}
	if cfgEnv.DBHost != "db.example.com" {
		t.Errorf("DBHost = %q, want db.example.com", cfgEnv.DBHost)
	}
	if cfgEnv.DBPort != 5433 {
		t.Errorf("DBPort = %d, want 5433", cfgEnv.DBPort)
	}
	if cfgEnv.DBName != "linko_prod" {
		t.Errorf("DBName = %q, want linko_prod", cfgEnv.DBName)
	}
	if got := cfgEnv.DatabaseURL(); got != "postgres://admin:s3cret@db.example.com:5433/linko_prod" {
		t.Errorf("DatabaseURL() = %q, want %q", got, "postgres://admin:s3cret@db.example.com:5433/linko_prod")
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
	if cfgEnv.ShutdownDrainDelay != 3*time.Second {
		t.Errorf("ShutdownDrainDelay = %s, want 3s", cfgEnv.ShutdownDrainDelay)
	}
	if cfgEnv.NewRelicLicenseKey != testNRLicenseKey {
		t.Errorf("NewRelicLicenseKey = %q, want %q", cfgEnv.NewRelicLicenseKey, testNRLicenseKey)
	}
	if cfgEnv.NewRelicAppName != "linko-api" {
		t.Errorf("NewRelicAppName = %q, want linko-api", cfgEnv.NewRelicAppName)
	}
	if cfgEnv.NewRelicAppLogForwardingEnabled {
		t.Errorf("NewRelicAppLogForwardingEnabled = true, want false from env")
	}
	if !cfgEnv.NewRelicAIMonitoringEnabled {
		t.Errorf("NewRelicAIMonitoringEnabled = false, want true from env")
	}
	if cfgEnv.NewRelicCustomInsightsEventsMaxSamplesStored != 50000 {
		t.Errorf("NewRelicCustomInsightsEventsMaxSamplesStored = %d, want 50000 from env", cfgEnv.NewRelicCustomInsightsEventsMaxSamplesStored)
	}
}

func TestLoadDotEnvFile(t *testing.T) {
	clearConfigEnv(t)

	envFile := filepath.Join(t.TempDir(), ".env")
	// Section headers and comments must be ignored by the env parser.
	content := "# Server\nPORT=9123\n\n# Database\nDB_USER=admin\nDB_HOST=db.local\nDB_PORT=5544\nDB_NAME=linko_test\nDB_SSL_ENABLED=true\nDB_MAX_OPEN_CONNS=40\nDB_MAX_IDLE_CONNS=15\nDB_CONN_MAX_LIFETIME=10m\n\n# Runtime\nENV=staging\nLOG_LEVEL=warn\nAUTO_MIGRATE=false\n"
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
	if cfg.LogLevel != "warn" {
		t.Errorf("LogLevel = %q, want warn", cfg.LogLevel)
	}
	if cfg.AutoMigrate {
		t.Errorf("AutoMigrate = true, want false")
	}
	if cfg.DBUser != "admin" {
		t.Errorf("DBUser = %q, want admin", cfg.DBUser)
	}
	if cfg.DBHost != "db.local" {
		t.Errorf("DBHost = %q, want db.local", cfg.DBHost)
	}
	if cfg.DBPort != 5544 {
		t.Errorf("DBPort = %d, want 5544", cfg.DBPort)
	}
	if cfg.DBName != "linko_test" {
		t.Errorf("DBName = %q, want linko_test", cfg.DBName)
	}
	if !cfg.DBSSLEnabled {
		t.Errorf("DBSSLEnabled = false, want true")
	}
	if cfg.DBMaxOpenConns != 40 || cfg.DBMaxIdleConns != 15 || cfg.DBConnMaxLifetime != 10*time.Minute {
		t.Errorf("unexpected DB pool config: %+v", cfg)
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
	t.Setenv("DB_HOST", "  localhost  ")
	t.Setenv("DB_USER", "  linko  ")
	t.Setenv("DB_NAME", "  linko  ")
	t.Setenv("DB_PASSWORD", "  linko  ")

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
	if cfg.DBHost != "localhost" {
		t.Errorf("DBHost = %q, want trimmed %q", cfg.DBHost, "localhost")
	}
	if cfg.DBUser != "linko" {
		t.Errorf("DBUser = %q, want trimmed %q", cfg.DBUser, "linko")
	}
	if cfg.DBName != "linko" {
		t.Errorf("DBName = %q, want trimmed %q", cfg.DBName, "linko")
	}
	if cfg.DBPassword != "linko" {
		t.Errorf("DBPassword = %q, want trimmed %q", cfg.DBPassword, "linko")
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
			name:       "empty db user",
			env:        map[string]string{"DB_USER": "   "},
			wantErrSub: "DB_USER must not be empty",
		},
		{
			name:       "empty db name",
			env:        map[string]string{"DB_NAME": "   "},
			wantErrSub: "DB_NAME must not be empty",
		},
		{
			name:       "db port out of range",
			env:        map[string]string{"DB_PORT": "70000"},
			wantErrSub: "DB_PORT must be between 1 and 65535",
		},
		{
			name:       "non-numeric db port",
			env:        map[string]string{"DB_PORT": "abc"},
			wantErrSub: "unmarshal config",
		},
		{
			name:       "db host control characters",
			env:        map[string]string{"DB_HOST": "local\nhost"},
			wantErrSub: "DB_HOST must not contain control characters",
		},
		{
			name:       "db password control characters",
			env:        map[string]string{"DB_PASSWORD": "pa\tss"},
			wantErrSub: "DB_PASSWORD must not contain control characters",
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
			name:       "shutdown drain delay negative",
			env:        map[string]string{"SHUTDOWN_DRAIN_DELAY": "-1s"},
			wantErrSub: "SHUTDOWN_DRAIN_DELAY must be >= 0",
		},
		{
			name:       "shutdown drain delay >= shutdown timeout",
			env:        map[string]string{"SHUTDOWN_TIMEOUT": "5s", "SHUTDOWN_DRAIN_DELAY": "5s"},
			wantErrSub: "SHUTDOWN_DRAIN_DELAY (5s) must be less than SHUTDOWN_TIMEOUT (5s)",
		},
		{
			name:       "new relic license key wrong length",
			env:        map[string]string{"NEW_RELIC_LICENSE_KEY": "too-short"},
			wantErrSub: "NEW_RELIC_LICENSE_KEY must be 40 characters when set",
		},
		{
			name:       "new relic app name too many rollups",
			env:        map[string]string{"NEW_RELIC_APP_NAME": "a;b;c;d"},
			wantErrSub: "NEW_RELIC_APP_NAME may contain at most 3 rollup application names",
		},
		{
			name:       "new relic max samples negative",
			env:        map[string]string{"NEW_RELIC_CUSTOM_INSIGHTS_EVENTS_MAX_SAMPLES_STORED": "-1"},
			wantErrSub: "NEW_RELIC_CUSTOM_INSIGHTS_EVENTS_MAX_SAMPLES_STORED must be between 0 and 100000",
		},
		{
			name:       "new relic max samples above cap",
			env:        map[string]string{"NEW_RELIC_CUSTOM_INSIGHTS_EVENTS_MAX_SAMPLES_STORED": "100001"},
			wantErrSub: "NEW_RELIC_CUSTOM_INSIGHTS_EVENTS_MAX_SAMPLES_STORED must be between 0 and 100000",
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
