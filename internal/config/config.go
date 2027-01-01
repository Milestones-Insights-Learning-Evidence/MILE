// Package config loads process settings without exposing secrets in errors.
package config

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds the validated settings of the server process, which also runs
// background work (ADR-05).
type Config struct {
	Env       string
	LogLevel  slog.Level
	AppDomain string
	HTTPAddr  string
	// DatabaseURL connects as the application role, mile_app (plan 4.6).
	DatabaseURL string
	// DatabaseMaxConns caps the connection pool. The default is provisional;
	// the final sizing is a Phase 8 item.
	DatabaseMaxConns int32
	// DatabaseAllowInsecure accepts, in production, a database connection that
	// does not verify the server's identity (docs/threat-model.md, TM-1).
	DatabaseAllowInsecure bool
	LicenseFile           string
	MetricsToken          string
	// SetupSecret protects first-run setup. Afterwards it does nothing.
	SetupSecret string
	// TrustedProxies are the reverse proxies in front of MILE.
	TrustedProxies    []netip.Prefix
	ReadTimeout       time.Duration
	ReadHeaderTimeout time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
	MaxBodyBytes      int64
}

// Load reads MILE_* variables only. Nothing has shipped under an earlier name, so
// there are deliberately no unprefixed or IMS_*/MINTERN_* aliases: an ambient
// DATABASE_URL or HTTP_ADDR belonging to another process must never reconfigure MILE.
// A direct value and its _FILE variant are mutually exclusive. Empty explicit values
// and malformed settings are errors, rather than silent defaults.
func Load() (Config, error) { return load(os.LookupEnv) }

func load(lookup func(string) (string, bool)) (Config, error) {
	var problems []error
	read := func(fallback, name string) string {
		value, err := readValue(lookup, true, fallback, name)
		if err != nil {
			problems = append(problems, err)
		}
		return value
	}
	c := Config{
		Env:          read("development", "MILE_ENV"),
		AppDomain:    read("localhost", "MILE_APP_DOMAIN"),
		HTTPAddr:     read("127.0.0.1:8000", "MILE_HTTP_ADDR"),
		DatabaseURL:  read("", "MILE_DATABASE_URL"),
		MetricsToken: read("", "MILE_METRICS_TOKEN"),
		SetupSecret:  read("", "MILE_SETUP_SECRET"),
	}
	c.LogLevel = logLevel(read("INFO", "MILE_LOG_LEVEL"), &problems)
	c.DatabaseAllowInsecure = allowInsecure(read("false", allowInsecureSetting), &problems)
	c.TrustedProxies = trustedProxies(read("", "MILE_TRUSTED_PROXIES"), &problems)
	if maxConns, err := strconv.ParseInt(read("10", "MILE_DATABASE_MAX_CONNS"), 10, 32); err == nil {
		c.DatabaseMaxConns = int32(maxConns)
	} else {
		problems = append(problems, errors.New("MILE_DATABASE_MAX_CONNS must be a whole number"))
	}
	var err error
	// This setting is itself a path; do not interpret its value as file contents.
	c.LicenseFile, err = readValue(lookup, false, "/etc/mile/mile_enterprise.lic", "MILE_LICENSE_FILE")
	if err != nil {
		problems = append(problems, err)
	}
	duration := func(fallback, name string) time.Duration {
		seconds, err := strconv.ParseInt(read(fallback, name), 10, 64)
		const maxSeconds = int64((1<<63 - 1) / time.Second)
		if err != nil || seconds <= 0 || seconds > maxSeconds {
			problems = append(problems, fmt.Errorf("%s must be a positive integer number of seconds within time.Duration range", name))
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	c.ReadTimeout = duration("10", "MILE_HTTP_READ_TIMEOUT_SEC")
	c.ReadHeaderTimeout = duration("5", "MILE_HTTP_READ_HEADER_TIMEOUT_SEC")
	c.WriteTimeout = duration("15", "MILE_HTTP_WRITE_TIMEOUT_SEC")
	c.IdleTimeout = duration("60", "MILE_HTTP_IDLE_TIMEOUT_SEC")
	c.ShutdownTimeout = duration("10", "MILE_HTTP_SHUTDOWN_TIMEOUT_SEC")
	c.MaxBodyBytes, err = strconv.ParseInt(read("1048576", "MILE_HTTP_MAX_BODY_BYTES"), 10, 64)
	if err != nil {
		problems = append(problems, errors.New("MILE_HTTP_MAX_BODY_BYTES must be a positive integer"))
	}
	if err := c.Validate(); err != nil {
		problems = append(problems, err)
	}
	if err := errors.Join(problems...); err != nil {
		return Config{}, err
	}
	return c, nil
}

// trustedProxies reads a comma-separated list of addresses and ranges.
func trustedProxies(list string, problems *[]error) []netip.Prefix {
	var proxies []netip.Prefix
	for item := range strings.SplitSeq(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(item)
		if err != nil {
			var address netip.Addr
			if address, err = netip.ParseAddr(item); err == nil {
				address = address.Unmap()
				prefix, err = address.Prefix(address.BitLen())
			}
		}
		// A range of every address would believe the header from anyone.
		if err != nil || prefix.Bits() == 0 {
			*problems = append(*problems, errors.New("MILE_TRUSTED_PROXIES must be a comma-separated list of addresses or ranges, such as 10.0.0.5 or 10.42.0.0/16, and not every address"))
			return nil
		}
		proxies = append(proxies, prefix.Masked())
	}
	return proxies
}

// Validate also protects callers that construct Config without Load.
func (c Config) Validate() error {
	var problems []error
	if c.Env != "development" && c.Env != "test" && c.Env != "production" {
		problems = append(problems, errors.New("MILE_ENV must be development, test, or production"))
	}
	if c.LogLevel != slog.LevelDebug && c.LogLevel != slog.LevelInfo && c.LogLevel != slog.LevelWarn && c.LogLevel != slog.LevelError {
		problems = append(problems, errors.New("MILE_LOG_LEVEL must be DEBUG, INFO, WARN, or ERROR"))
	}
	if c.AppDomain == "" || strings.ContainsAny(c.AppDomain, "/?#@ \t\r\n") {
		problems = append(problems, errors.New("MILE_APP_DOMAIN must be a host name without scheme, path, or credentials"))
	}
	host, port, err := net.SplitHostPort(c.HTTPAddr)
	if err != nil || !validPort(port) {
		problems = append(problems, errors.New("MILE_HTTP_ADDR must be a host:port address with port 1-65535"))
	}
	if err := validDatabaseURL("MILE_DATABASE_URL", "the application role, mile_app", c.DatabaseURL); err != nil {
		problems = append(problems, err)
	}
	if c.DatabaseMaxConns < 2 || c.DatabaseMaxConns > 100 {
		problems = append(problems, errors.New("MILE_DATABASE_MAX_CONNS must be from 2 to 100"))
	}
	if c.LicenseFile == "" {
		problems = append(problems, errors.New("MILE_LICENSE_FILE must not be empty"))
	}
	for _, setting := range []struct {
		name  string
		value time.Duration
	}{
		{"MILE_HTTP_READ_TIMEOUT_SEC", c.ReadTimeout},
		{"MILE_HTTP_READ_HEADER_TIMEOUT_SEC", c.ReadHeaderTimeout},
		{"MILE_HTTP_WRITE_TIMEOUT_SEC", c.WriteTimeout},
		{"MILE_HTTP_IDLE_TIMEOUT_SEC", c.IdleTimeout},
		{"MILE_HTTP_SHUTDOWN_TIMEOUT_SEC", c.ShutdownTimeout},
	} {
		if setting.value <= 0 {
			problems = append(problems, fmt.Errorf("%s must be positive", setting.name))
		}
	}
	if c.MaxBodyBytes <= 0 {
		problems = append(problems, errors.New("MILE_HTTP_MAX_BODY_BYTES must be positive"))
	}
	if strings.ContainsAny(c.MetricsToken, " \t\r\n") {
		problems = append(problems, errors.New("MILE_METRICS_TOKEN must not contain whitespace"))
	}
	if c.SetupSecret != "" && (len(c.SetupSecret) < 32 || strings.ContainsAny(c.SetupSecret, " \t\r\n")) {
		problems = append(problems, errors.New("MILE_SETUP_SECRET must be at least 32 characters without whitespace; generate one with: openssl rand -hex 32"))
	}
	loopback := host == "localhost"
	if ip := net.ParseIP(host); ip != nil {
		loopback = ip.IsLoopback()
	}
	if (c.Env == "production" || !loopback) && len(c.MetricsToken) < 32 {
		problems = append(problems, errors.New("MILE_METRICS_TOKEN or MILE_METRICS_TOKEN_FILE must provide at least 32 characters in production or when listening beyond loopback; generate one with: openssl rand -hex 32"))
	}
	if c.Env == "production" && (c.AppDomain == "localhost" || c.AppDomain == "127.0.0.1" || c.AppDomain == "::1") {
		problems = append(problems, errors.New("MILE_APP_DOMAIN must identify the deployment in production"))
	}
	return errors.Join(problems...)
}

// LogValue omits credentials and secret paths from structured logs.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(slog.String("environment", c.Env), slog.String("log_level", c.LogLevel.String()),
		slog.String("http_addr", c.HTTPAddr), slog.Bool("database_configured", c.DatabaseURL != ""),
		slog.Bool("metrics_auth_configured", c.MetricsToken != ""))
}

// MigrateConfig holds the settings of `mile migrate`. It reads nothing about
// HTTP, so a server setting such as the container's public listening address
// cannot stop a migration.
type MigrateConfig struct {
	Env      string
	LogLevel slog.Level
	// DatabaseURL connects as the owner of the database, mile_migrator.
	DatabaseURL string
	// DatabaseAllowInsecure has the meaning it has in Config.
	DatabaseAllowInsecure bool
}

// LoadMigrate reads the settings of `mile migrate`, under the same rules as Load.
func LoadMigrate() (MigrateConfig, error) { return loadMigrate(os.LookupEnv) }

func loadMigrate(lookup func(string) (string, bool)) (MigrateConfig, error) {
	var problems []error
	read := func(fallback, name string) string {
		value, err := readValue(lookup, true, fallback, name)
		if err != nil {
			problems = append(problems, err)
		}
		return value
	}
	c := MigrateConfig{
		Env:         read("development", "MILE_ENV"),
		DatabaseURL: read("", "MILE_DATABASE_MIGRATOR_URL"),
	}
	c.LogLevel = logLevel(read("INFO", "MILE_LOG_LEVEL"), &problems)
	c.DatabaseAllowInsecure = allowInsecure(read("false", allowInsecureSetting), &problems)
	if c.Env != "development" && c.Env != "test" && c.Env != "production" {
		problems = append(problems, errors.New("MILE_ENV must be development, test, or production"))
	}
	if err := validDatabaseURL("MILE_DATABASE_MIGRATOR_URL", "the owner of the database, mile_migrator", c.DatabaseURL); err != nil {
		problems = append(problems, err)
	}
	if err := errors.Join(problems...); err != nil {
		return MigrateConfig{}, err
	}
	return c, nil
}

// LogValue omits the database URL, which holds a password.
func (c MigrateConfig) LogValue() slog.Value {
	return slog.GroupValue(slog.String("environment", c.Env), slog.String("log_level", c.LogLevel.String()))
}

func logLevel(value string, problems *[]error) slog.Level {
	switch strings.ToUpper(value) {
	case "DEBUG":
		return slog.LevelDebug
	case "INFO":
		return slog.LevelInfo
	case "WARN":
		return slog.LevelWarn
	case "ERROR":
		return slog.LevelError
	}
	*problems = append(*problems, errors.New("MILE_LOG_LEVEL must be DEBUG, INFO, WARN, or ERROR"))
	return slog.LevelInfo
}

const allowInsecureSetting = "MILE_DATABASE_ALLOW_INSECURE"

// allowInsecure accepts only the two exact words, so that a typing mistake
// cannot weaken the connection.
func allowInsecure(value string, problems *[]error) bool {
	if value != "true" && value != "false" {
		*problems = append(*problems, errors.New(allowInsecureSetting+" must be true or false"))
	}
	return value == "true"
}

// validDatabaseURL requires a postgres:// URL with a host, given either in the
// authority (postgres://db.example:5432/mile) or, for a Unix socket, as a host
// parameter (postgres:///mile?host=/var/run/postgresql). The error names the
// setting and the role it must connect as, never the value: the URL holds a
// password, and url.Parse errors repeat their input.
func validDatabaseURL(name, role, value string) error {
	if value == "" {
		return fmt.Errorf("%s or %s_FILE is required: a postgres:// URL that connects as %s", name, name, role)
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || (u.Host == "" && u.Query().Get("host") == "") {
		return fmt.Errorf("%s must be a valid postgres:// or postgresql:// URL with a host (or ?host= for a Unix socket)", name)
	}
	return nil
}

func validPort(value string) bool {
	port, err := strconv.Atoi(value)
	return err == nil && port > 0 && port <= 65535
}

func readValue(lookup func(string) (string, bool), files bool, fallback, name string) (string, error) {
	var selectedName, selectedValue string
	fromFile := false
	keys := []string{name}
	if files {
		keys = append(keys, name+"_FILE")
	}
	for _, key := range keys {
		if value, ok := lookup(key); ok {
			if selectedName != "" {
				return "", fmt.Errorf("%s and %s are mutually exclusive", selectedName, key)
			}
			if strings.TrimSpace(value) == "" {
				return "", fmt.Errorf("%s must not be empty", key)
			}
			selectedName, selectedValue, fromFile = key, value, key != name
		}
	}
	if selectedName == "" {
		return fallback, nil
	}
	if !fromFile {
		return selectedValue, nil
	}
	file, err := os.Open(selectedValue)
	if err != nil {
		return "", fmt.Errorf("%s could not be read", selectedName)
	}
	defer file.Close()
	const maxSecretBytes = 64 * 1024
	data, err := io.ReadAll(io.LimitReader(file, maxSecretBytes+1))
	if err != nil || len(data) > maxSecretBytes {
		return "", fmt.Errorf("%s must be readable and at most 64 KiB", selectedName)
	}
	value := strings.TrimRight(string(data), "\r\n")
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%s contains an empty value", selectedName)
	}
	return value, nil
}
