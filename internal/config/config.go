package config

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

const (
	DefaultPort              = 8899
	DefaultEnv               = "development"
	DefaultDatabaseDSN       = "postgres://linko:linko@localhost:5432/linko"
	DefaultDBSSLEnabled      = false
	DefaultDBMaxOpenConns    = 25
	DefaultDBMaxIdleConns    = 10
	DefaultDBConnMaxLifetime = 5 * time.Minute
	DefaultShutdownTimeout   = 10 * time.Second
	DefaultNewRelicAppName   = "linko"

	MinPort = 1
	MaxPort = 65535
)

var allowedEnvs = []string{"development", "staging", "production", "test"}

var envAliases = map[string]string{
	"dev":   "development",
	"stage": "staging",
	"prod":  "production",
}

type Config struct {
	Port               int           `mapstructure:"PORT"`
	DatabaseDSN        string        `mapstructure:"DATABASE_URL"`
	DBSSLEnabled       bool          `mapstructure:"DB_SSL_ENABLED"`
	DBMaxOpenConns     int           `mapstructure:"DB_MAX_OPEN_CONNS"`
	DBMaxIdleConns     int           `mapstructure:"DB_MAX_IDLE_CONNS"`
	DBConnMaxLifetime  time.Duration `mapstructure:"DB_CONN_MAX_LIFETIME"`
	ShutdownTimeout    time.Duration `mapstructure:"SHUTDOWN_TIMEOUT"`
	NewRelicLicenseKey string        `mapstructure:"NEW_RELIC_LICENSE_KEY"`
	NewRelicAppName    string        `mapstructure:"NEW_RELIC_APP_NAME"`
	Env                string        `mapstructure:"ENV"`
	Hostname           string        `mapstructure:"-"`
	LogFile            string        `mapstructure:"LINKO_LOG_FILE"`
	AutoMigrate        bool          `mapstructure:"AUTO_MIGRATE"`
}

func Load(args []string) (Config, error) {
	v := viper.New()

	v.SetDefault("PORT", DefaultPort)
	v.SetDefault("DATABASE_URL", DefaultDatabaseDSN)
	v.SetDefault("DB_SSL_ENABLED", DefaultDBSSLEnabled)
	v.SetDefault("DB_MAX_OPEN_CONNS", DefaultDBMaxOpenConns)
	v.SetDefault("DB_MAX_IDLE_CONNS", DefaultDBMaxIdleConns)
	v.SetDefault("DB_CONN_MAX_LIFETIME", DefaultDBConnMaxLifetime)
	v.SetDefault("SHUTDOWN_TIMEOUT", DefaultShutdownTimeout)
	v.SetDefault("NEW_RELIC_LICENSE_KEY", "")
	v.SetDefault("NEW_RELIC_APP_NAME", DefaultNewRelicAppName)
	v.SetDefault("ENV", DefaultEnv)
	v.SetDefault("LINKO_LOG_FILE", "")
	v.SetDefault("AUTO_MIGRATE", true)

	// Load optional .env file if present (environment variables and flags take precedence).
	configFile := strings.TrimSpace(os.Getenv("CONFIG_FILE"))
	if configFile == "" {
		configFile = ".env"
	}
	v.SetConfigFile(configFile)
	v.SetConfigType("env")
	if err := v.ReadInConfig(); err != nil && !errors.Is(err, os.ErrNotExist) {
		var notFound viper.ConfigFileNotFoundError
		if !errors.As(err, &notFound) {
			return Config{}, fmt.Errorf("read config file %q: %w", configFile, err)
		}
	}

	v.AutomaticEnv()
	envKeys := []string{
		"PORT",
		"DATABASE_URL",
		"DB_SSL_ENABLED",
		"DB_MAX_OPEN_CONNS",
		"DB_MAX_IDLE_CONNS",
		"DB_CONN_MAX_LIFETIME",
		"SHUTDOWN_TIMEOUT",
		"NEW_RELIC_LICENSE_KEY",
		"NEW_RELIC_APP_NAME",
		"ENV",
		"LINKO_LOG_FILE",
		"AUTO_MIGRATE",
	}
	for _, key := range envKeys {
		if err := v.BindEnv(key); err != nil {
			return Config{}, fmt.Errorf("bind env %s: %w", key, err)
		}
	}

	fs := pflag.NewFlagSet("linko", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.IntP("port", "p", DefaultPort, "port to listen on")
	fs.String("dsn", DefaultDatabaseDSN, "PostgreSQL connection string (DSN)")
	fs.Bool("auto-migrate", true, "run Goose database migrations automatically on startup")

	if err := fs.Parse(normalizeLegacyFlags(args)); err != nil {
		return Config{}, fmt.Errorf("parse flags: %w", err)
	}

	flagBindings := map[string]string{
		"PORT":         "port",
		"DATABASE_URL": "dsn",
		"AUTO_MIGRATE": "auto-migrate",
	}
	for key, flagName := range flagBindings {
		if err := v.BindPFlag(key, fs.Lookup(flagName)); err != nil {
			return Config{}, fmt.Errorf("bind flag %s: %w", flagName, err)
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return Config{}, fmt.Errorf("unmarshal config: %w", err)
	}

	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}
	cfg.Hostname = hostname

	cfg.Sanitize()
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}

	return cfg, nil
}

// Sanitize trims whitespace, normalizes environment names/aliases, and cleans file paths.
func (c *Config) Sanitize() {
	c.DatabaseDSN = strings.TrimSpace(c.DatabaseDSN)

	c.Env = strings.ToLower(strings.TrimSpace(c.Env))
	if c.Env == "" {
		c.Env = DefaultEnv
	} else if canonical, ok := envAliases[c.Env]; ok {
		c.Env = canonical
	}

	c.LogFile = strings.TrimSpace(c.LogFile)
	if c.LogFile != "" {
		c.LogFile = filepath.Clean(c.LogFile)
	}

	c.Hostname = strings.TrimSpace(c.Hostname)
	if c.Hostname == "" {
		c.Hostname = "unknown"
	}

	c.NewRelicLicenseKey = strings.TrimSpace(c.NewRelicLicenseKey)
	c.NewRelicAppName = strings.TrimSpace(c.NewRelicAppName)
	if c.NewRelicAppName == "" {
		c.NewRelicAppName = DefaultNewRelicAppName
	}
}

// Validate checks all configuration fields and joins any validation errors.
func (c Config) Validate() error {
	var errs []error

	if c.Port < MinPort || c.Port > MaxPort {
		errs = append(errs, fmt.Errorf("port must be between %d and %d, got %d", MinPort, MaxPort, c.Port))
	}

	if !slices.Contains(allowedEnvs, c.Env) {
		errs = append(errs, fmt.Errorf("env must be one of %v, got %q", allowedEnvs, c.Env))
	}

	if err := validateDatabaseDSN(c.DatabaseDSN); err != nil {
		errs = append(errs, err)
	}

	if c.DBMaxOpenConns < 1 {
		errs = append(errs, fmt.Errorf("DB_MAX_OPEN_CONNS must be >= 1, got %d", c.DBMaxOpenConns))
	}

	if c.DBMaxIdleConns < 0 {
		errs = append(errs, fmt.Errorf("DB_MAX_IDLE_CONNS must be >= 0, got %d", c.DBMaxIdleConns))
	} else if c.DBMaxOpenConns >= 1 && c.DBMaxIdleConns > c.DBMaxOpenConns {
		errs = append(errs, fmt.Errorf("DB_MAX_IDLE_CONNS (%d) must not exceed DB_MAX_OPEN_CONNS (%d)", c.DBMaxIdleConns, c.DBMaxOpenConns))
	}

	if c.DBConnMaxLifetime <= 0 {
		errs = append(errs, fmt.Errorf("DB_CONN_MAX_LIFETIME must be > 0, got %s", c.DBConnMaxLifetime))
	}

	if c.ShutdownTimeout <= 0 {
		errs = append(errs, fmt.Errorf("SHUTDOWN_TIMEOUT must be > 0, got %s", c.ShutdownTimeout))
	}

	if err := validateLogFile(c.LogFile); err != nil {
		errs = append(errs, err)
	}

	if c.Hostname == "" || containsControlChar(c.Hostname) {
		errs = append(errs, errors.New("hostname must not be empty or contain control characters"))
	}

	return errors.Join(errs...)
}

func validateDatabaseDSN(dsn string) error {
	if dsn == "" {
		return errors.New("database DSN must not be empty")
	}
	if containsControlChar(dsn) {
		return errors.New("database DSN must not contain control characters")
	}

	pgCfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("database DSN is invalid (%s)", redactDSNError(dsn, err))
	}
	if strings.TrimSpace(pgCfg.Host) == "" {
		return errors.New("database DSN must specify a host")
	}
	if strings.TrimSpace(pgCfg.Database) == "" {
		return errors.New("database DSN must specify a database name")
	}
	return nil
}

func validateLogFile(logFile string) error {
	if logFile == "" {
		return nil
	}
	if containsControlChar(logFile) {
		return errors.New("log file path must not contain control characters")
	}
	if logFile == "." || logFile == string(filepath.Separator) {
		return fmt.Errorf("log file path %q must point to a file, not a directory", logFile)
	}
	if info, err := os.Stat(logFile); err == nil && info.IsDir() {
		return fmt.Errorf("log file path %q points to an existing directory", logFile)
	}
	parent := filepath.Dir(logFile)
	if info, err := os.Stat(parent); err == nil && !info.IsDir() {
		return fmt.Errorf("log file parent %q is not a directory", parent)
	}
	return nil
}

func containsControlChar(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) != -1
}

// redactDSNError prevents leaking raw DSN credentials in startup validation error messages.
func redactDSNError(rawDSN string, err error) string {
	msg := err.Error()
	msg = strings.ReplaceAll(msg, rawDSN, "[REDACTED_DSN]")
	if u, parseErr := url.Parse(rawDSN); parseErr == nil && u.User != nil {
		if pw, ok := u.User.Password(); ok && pw != "" {
			msg = strings.ReplaceAll(msg, pw, "[REDACTED]")
		}
	}
	return msg
}

// normalizeLegacyFlags preserves compatibility with standard Go single-dash flags
// (e.g. -port, -dsn, -auto-migrate) alongside POSIX --port / -p flags.
func normalizeLegacyFlags(args []string) []string {
	normalized := make([]string, len(args))
	for i, arg := range args {
		switch {
		case arg == "-port" || strings.HasPrefix(arg, "-port="):
			normalized[i] = "-" + arg
		case arg == "-dsn" || strings.HasPrefix(arg, "-dsn="):
			normalized[i] = "-" + arg
		case arg == "-auto-migrate" || strings.HasPrefix(arg, "-auto-migrate="):
			normalized[i] = "-" + arg
		default:
			normalized[i] = arg
		}
	}
	return normalized
}
