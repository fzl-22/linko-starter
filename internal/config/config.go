package config

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

const (
	DefaultPort               = 8899
	DefaultEnv                = "development"
	DefaultDBUser             = "linko"
	DefaultDBPassword         = "linko"
	DefaultDBHost             = "localhost"
	DefaultDBPort             = 5432
	DefaultDBName             = "linko"
	DefaultDBSSLEnabled       = false
	DefaultDBMaxOpenConns     = 25
	DefaultDBMaxIdleConns     = 10
	DefaultDBConnMaxLifetime  = 5 * time.Minute
	DefaultShutdownTimeout    = 10 * time.Second
	DefaultShutdownDrainDelay = 2 * time.Second
	DefaultOTELServiceName    = "linko"
	DefaultOTELLogForwarding  = true
	TemporalityDelta          = "delta"
	TemporalityCumulative     = "cumulative"

	MinPort = 1
	MaxPort = 65535
)

var (
	allowedEnvs          = []string{"development", "staging", "production", "test"}
	allowedLogLevels     = []string{"debug", "info", "warn", "error"}
	allowedTemporalities = []string{"", TemporalityDelta, TemporalityCumulative}
)

var envAliases = map[string]string{
	"dev":   "development",
	"stage": "staging",
	"prod":  "production",
}

var logLevelAliases = map[string]string{
	"warning": "warn",
}

type Config struct {
	Port                     int           `mapstructure:"PORT"`
	DBUser                   string        `mapstructure:"DB_USER"`
	DBPassword               string        `mapstructure:"DB_PASSWORD"`
	DBHost                   string        `mapstructure:"DB_HOST"`
	DBPort                   int           `mapstructure:"DB_PORT"`
	DBName                   string        `mapstructure:"DB_NAME"`
	DBSSLEnabled             bool          `mapstructure:"DB_SSL_ENABLED"`
	DBMaxOpenConns           int           `mapstructure:"DB_MAX_OPEN_CONNS"`
	DBMaxIdleConns           int           `mapstructure:"DB_MAX_IDLE_CONNS"`
	DBConnMaxLifetime        time.Duration `mapstructure:"DB_CONN_MAX_LIFETIME"`
	ShutdownTimeout          time.Duration `mapstructure:"SHUTDOWN_TIMEOUT"`
	ShutdownDrainDelay       time.Duration `mapstructure:"SHUTDOWN_DRAIN_DELAY"`
	OTELServiceName          string        `mapstructure:"OTEL_SERVICE_NAME"`
	OTELExporterOTLPEndpoint string        `mapstructure:"OTEL_EXPORTER_OTLP_ENDPOINT"`
	OTELExporterOTLPHeaders  string        `mapstructure:"OTEL_EXPORTER_OTLP_HEADERS"`
	OTELLogForwardingEnabled bool          `mapstructure:"OTEL_LOG_FORWARDING_ENABLED"`
	OTELMetricsTemporality   string        `mapstructure:"OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE"`
	Env                      string        `mapstructure:"ENV"`
	LogLevel                 string        `mapstructure:"LOG_LEVEL"`
	Hostname                 string        `mapstructure:"-"`
	LogFile                  string        `mapstructure:"LINKO_LOG_FILE"`
	AutoMigrate              bool          `mapstructure:"AUTO_MIGRATE"`
}

func Load(args []string) (Config, error) {
	v := viper.New()

	v.SetDefault("PORT", DefaultPort)
	v.SetDefault("DB_USER", DefaultDBUser)
	v.SetDefault("DB_PASSWORD", DefaultDBPassword)
	v.SetDefault("DB_HOST", DefaultDBHost)
	v.SetDefault("DB_PORT", DefaultDBPort)
	v.SetDefault("DB_NAME", DefaultDBName)
	v.SetDefault("DB_SSL_ENABLED", DefaultDBSSLEnabled)
	v.SetDefault("DB_MAX_OPEN_CONNS", DefaultDBMaxOpenConns)
	v.SetDefault("DB_MAX_IDLE_CONNS", DefaultDBMaxIdleConns)
	v.SetDefault("DB_CONN_MAX_LIFETIME", DefaultDBConnMaxLifetime)
	v.SetDefault("SHUTDOWN_TIMEOUT", DefaultShutdownTimeout)
	v.SetDefault("SHUTDOWN_DRAIN_DELAY", DefaultShutdownDrainDelay)
	v.SetDefault("OTEL_SERVICE_NAME", DefaultOTELServiceName)
	v.SetDefault("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	v.SetDefault("OTEL_EXPORTER_OTLP_HEADERS", "")
	v.SetDefault("OTEL_LOG_FORWARDING_ENABLED", DefaultOTELLogForwarding)
	v.SetDefault("OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE", "")
	v.SetDefault("ENV", DefaultEnv)
	v.SetDefault("LOG_LEVEL", "")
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
		"DB_USER",
		"DB_PASSWORD",
		"DB_HOST",
		"DB_PORT",
		"DB_NAME",
		"DB_SSL_ENABLED",
		"DB_MAX_OPEN_CONNS",
		"DB_MAX_IDLE_CONNS",
		"DB_CONN_MAX_LIFETIME",
		"SHUTDOWN_TIMEOUT",
		"SHUTDOWN_DRAIN_DELAY",
		"OTEL_SERVICE_NAME",
		"OTEL_EXPORTER_OTLP_ENDPOINT",
		"OTEL_EXPORTER_OTLP_HEADERS",
		"OTEL_LOG_FORWARDING_ENABLED",
		"OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE",
		"ENV",
		"LOG_LEVEL",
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
	fs.Bool("auto-migrate", true, "run Goose database migrations automatically on startup")

	if err := fs.Parse(normalizeLegacyFlags(args)); err != nil {
		return Config{}, fmt.Errorf("parse flags: %w", err)
	}

	flagBindings := map[string]string{
		"PORT":         "port",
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

// DatabaseURL builds the PostgreSQL connection URL from the granular
// database settings. The password (and any other component) is URL-escaped,
// so special characters such as @, : or / in DB_PASSWORD don't break the DSN.
func (c Config) DatabaseURL() string {
	user := url.User(c.DBUser)
	if c.DBPassword != "" {
		user = url.UserPassword(c.DBUser, c.DBPassword)
	}
	u := url.URL{
		Scheme: "postgres",
		User:   user,
		Host:   net.JoinHostPort(c.DBHost, strconv.Itoa(c.DBPort)),
		Path:   c.DBName,
	}
	return u.String()
}

// OTLPHeadersMap parses OTEL_EXPORTER_OTLP_HEADERS ("k1=v1,k2=v2") into a map,
// applying W3C/OTel percent-decoding on values.
func (c Config) OTLPHeadersMap() (map[string]string, error) {
	if c.OTELExporterOTLPHeaders == "" {
		return nil, nil
	}
	headers := make(map[string]string)
	for pair := range strings.SplitSeq(c.OTELExporterOTLPHeaders, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		k, v, ok := strings.Cut(pair, "=")
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if !ok || k == "" {
			return nil, fmt.Errorf("OTEL_EXPORTER_OTLP_HEADERS entry %q must be key=value", pair)
		}
		decoded, err := url.PathUnescape(v)
		if err != nil {
			return nil, fmt.Errorf("OTEL_EXPORTER_OTLP_HEADERS invalid percent-encoding for %q: %w", k, err)
		}
		headers[k] = decoded
	}
	return headers, nil
}

// EffectiveOTELMetricsTemporality returns the configured metric temporality,
// auto-selecting "delta" for New Relic OTLP endpoints (*.nr-data.net) and
// "cumulative" for other backends when unset.
func (c Config) EffectiveOTELMetricsTemporality() string {
	if c.OTELMetricsTemporality != "" {
		return c.OTELMetricsTemporality
	}
	if u, err := url.Parse(c.OTELExporterOTLPEndpoint); err == nil {
		host := strings.ToLower(u.Hostname())
		if host == "nr-data.net" || strings.HasSuffix(host, ".nr-data.net") {
			return TemporalityDelta
		}
	}
	return TemporalityCumulative
}

// Sanitize trims whitespace, normalizes environment/log-level names, and cleans file paths.
func (c *Config) Sanitize() {
	c.DBUser = strings.TrimSpace(c.DBUser)
	c.DBPassword = strings.TrimSpace(c.DBPassword)
	c.DBHost = strings.TrimSpace(c.DBHost)
	c.DBName = strings.TrimSpace(c.DBName)

	c.Env = strings.ToLower(strings.TrimSpace(c.Env))
	if c.Env == "" {
		c.Env = DefaultEnv
	} else if canonical, ok := envAliases[c.Env]; ok {
		c.Env = canonical
	}

	c.LogLevel = strings.ToLower(strings.TrimSpace(c.LogLevel))
	if canonical, ok := logLevelAliases[c.LogLevel]; ok {
		c.LogLevel = canonical
	}
	if c.LogLevel == "" {
		if c.Env == "production" {
			c.LogLevel = "info"
		} else {
			c.LogLevel = "debug"
		}
	}

	c.LogFile = strings.TrimSpace(c.LogFile)
	if c.LogFile != "" {
		c.LogFile = filepath.Clean(c.LogFile)
	}

	c.Hostname = strings.TrimSpace(c.Hostname)
	if c.Hostname == "" {
		c.Hostname = "unknown"
	}

	c.OTELServiceName = strings.TrimSpace(c.OTELServiceName)
	if c.OTELServiceName == "" {
		c.OTELServiceName = DefaultOTELServiceName
	}
	c.OTELExporterOTLPEndpoint = strings.TrimSpace(c.OTELExporterOTLPEndpoint)
	c.OTELExporterOTLPHeaders = strings.TrimSpace(c.OTELExporterOTLPHeaders)
	c.OTELMetricsTemporality = strings.ToLower(strings.TrimSpace(c.OTELMetricsTemporality))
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

	if !slices.Contains(allowedLogLevels, c.LogLevel) {
		errs = append(errs, fmt.Errorf("LOG_LEVEL must be one of %v, got %q", allowedLogLevels, c.LogLevel))
	}

	for _, f := range []struct{ name, value string }{
		{"DB_USER", c.DBUser},
		{"DB_HOST", c.DBHost},
		{"DB_NAME", c.DBName},
	} {
		if strings.TrimSpace(f.value) == "" {
			errs = append(errs, fmt.Errorf("%s must not be empty", f.name))
		}
	}

	for _, f := range []struct{ name, value string }{
		{"DB_USER", c.DBUser},
		{"DB_PASSWORD", c.DBPassword},
		{"DB_HOST", c.DBHost},
		{"DB_NAME", c.DBName},
	} {
		if containsControlChar(f.value) {
			errs = append(errs, fmt.Errorf("%s must not contain control characters", f.name))
		}
	}

	if c.DBPort < MinPort || c.DBPort > MaxPort {
		errs = append(errs, fmt.Errorf("DB_PORT must be between %d and %d, got %d", MinPort, MaxPort, c.DBPort))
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

	if c.ShutdownDrainDelay < 0 {
		errs = append(errs, fmt.Errorf("SHUTDOWN_DRAIN_DELAY must be >= 0, got %s", c.ShutdownDrainDelay))
	} else if c.ShutdownTimeout > 0 && c.ShutdownDrainDelay >= c.ShutdownTimeout {
		errs = append(errs, fmt.Errorf("SHUTDOWN_DRAIN_DELAY (%s) must be less than SHUTDOWN_TIMEOUT (%s)", c.ShutdownDrainDelay, c.ShutdownTimeout))
	}

	if containsControlChar(c.OTELServiceName) {
		errs = append(errs, errors.New("OTEL_SERVICE_NAME must not contain control characters"))
	}

	if c.OTELExporterOTLPEndpoint != "" {
		if containsControlChar(c.OTELExporterOTLPEndpoint) {
			errs = append(errs, errors.New("OTEL_EXPORTER_OTLP_ENDPOINT must not contain control characters"))
		} else if u, err := url.Parse(c.OTELExporterOTLPEndpoint); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			errs = append(errs, fmt.Errorf("OTEL_EXPORTER_OTLP_ENDPOINT must be a valid http:// or https:// URL, got %q", c.OTELExporterOTLPEndpoint))
		}
	}

	if c.OTELExporterOTLPHeaders != "" {
		if containsControlChar(c.OTELExporterOTLPHeaders) {
			errs = append(errs, errors.New("OTEL_EXPORTER_OTLP_HEADERS must not contain control characters"))
		} else if _, err := c.OTLPHeadersMap(); err != nil {
			errs = append(errs, err)
		}
	}

	if !slices.Contains(allowedTemporalities, c.OTELMetricsTemporality) {
		errs = append(errs, fmt.Errorf(
			"OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE must be %q or %q when set, got %q",
			TemporalityDelta,
			TemporalityCumulative,
			c.OTELMetricsTemporality,
		))
	}

	if err := validateLogFile(c.LogFile); err != nil {
		errs = append(errs, err)
	}

	if c.Hostname == "" || containsControlChar(c.Hostname) {
		errs = append(errs, errors.New("hostname must not be empty or contain control characters"))
	}

	return errors.Join(errs...)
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

// normalizeLegacyFlags preserves compatibility with standard Go single-dash flags
// (e.g. -port, -auto-migrate) alongside POSIX --port / -p flags.
func normalizeLegacyFlags(args []string) []string {
	normalized := make([]string, len(args))
	for i, arg := range args {
		switch {
		case arg == "-port" || strings.HasPrefix(arg, "-port="):
			normalized[i] = "-" + arg
		case arg == "-auto-migrate" || strings.HasPrefix(arg, "-auto-migrate="):
			normalized[i] = "-" + arg
		default:
			normalized[i] = arg
		}
	}
	return normalized
}
