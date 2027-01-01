package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testDatabaseURL = "postgres://mile_app@localhost:5432/mile"

func lookupMap(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) { value, ok := values[key]; return value, ok }
}

// withDatabase adds the one setting serve requires, unless the test sets it.
func withDatabase(values map[string]string) map[string]string {
	out := map[string]string{}
	for key, value := range values {
		out[key] = value
	}
	_, url := values["MILE_DATABASE_URL"]
	_, file := values["MILE_DATABASE_URL_FILE"]
	if !url && !file {
		out["MILE_DATABASE_URL"] = testDatabaseURL
	}
	return out
}

func TestDefaults(t *testing.T) {
	c, err := load(lookupMap(withDatabase(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != "127.0.0.1:8000" || c.ReadHeaderTimeout != 5*time.Second || c.MaxBodyBytes != 1048576 || c.DatabaseMaxConns != 10 {
		t.Fatalf("unexpected safe defaults: %#v", c)
	}
	if c.LicenseFile != "/etc/mile/mile_enterprise.lic" {
		t.Fatalf("unexpected license path: %q", c.LicenseFile)
	}
}

func TestServeRequiresTheApplicationDatabaseURL(t *testing.T) {
	_, err := load(lookupMap(nil))
	if err == nil {
		t.Fatal("serve configuration without a database URL was accepted")
	}
	for _, want := range []string{"MILE_DATABASE_URL_FILE", "mile_app"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not say %q", err, want)
		}
	}
}

func TestSecretFileLoading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "database-secret")
	secret := "postgres://mile:secret@localhost:5432/mile"
	if err := os.WriteFile(path, []byte(secret+"\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := load(lookupMap(withDatabase(map[string]string{
		"MILE_DATABASE_URL_FILE":     path,
		"MILE_HTTP_ADDR":             "localhost:9000",
		"MILE_HTTP_READ_TIMEOUT_SEC": "12",
	})))
	if err != nil {
		t.Fatal(err)
	}
	if c.DatabaseURL != secret || c.HTTPAddr != "localhost:9000" || c.ReadTimeout != 12*time.Second {
		t.Fatal("secret file loading failed")
	}
}

// Nothing has shipped under an earlier name, so unprefixed and IMS_*/MINTERN_*
// variables must be inert: an ambient DATABASE_URL or HTTP_ADDR from an unrelated
// process must neither reconfigure MILE nor collide with its own MILE_* setting.
func TestLegacyAndUnprefixedVariablesAreIgnored(t *testing.T) {
	c, err := load(lookupMap(map[string]string{
		"DATABASE_URL":              "postgres://other-app@db.invalid/other",
		"MILE_DATABASE_URL":         "postgres://mile@localhost:5432/mile",
		"HTTP_ADDR":                 "0.0.0.0:9999",
		"APP_DOMAIN":                "other.example.org",
		"REDIS_ADDR":                "redis.invalid:6379",
		"IMS_ENV":                   "production",
		"IMS_HTTP_ADDR":             "0.0.0.0:7777",
		"MINTERN_LICENSE_FILE":      "/tmp/stale.lic",
		"HTTP_READ_TIMEOUT_SEC":     "99",
		"IMS_HTTP_IDLE_TIMEOUT_SEC": "99",
	}))
	if err != nil {
		t.Fatalf("ambient non-MILE variables must not affect startup: %v", err)
	}
	if c.DatabaseURL != "postgres://mile@localhost:5432/mile" {
		t.Fatalf("MILE_DATABASE_URL was overridden: %q", c.DatabaseURL)
	}
	if c.Env != "development" || c.HTTPAddr != "127.0.0.1:8000" || c.AppDomain != "localhost" ||
		c.LicenseFile != "/etc/mile/mile_enterprise.lic" ||
		c.ReadTimeout != 10*time.Second || c.IdleTimeout != 60*time.Second {
		t.Fatalf("legacy or unprefixed variable leaked into configuration: %#v", c)
	}
}

func TestInvalidExplicitConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values map[string]string
		want   string
	}{
		{"malformed duration", map[string]string{"MILE_HTTP_READ_TIMEOUT_SEC": "ten"}, "MILE_HTTP_READ_TIMEOUT_SEC"},
		{"overflow", map[string]string{"MILE_HTTP_READ_TIMEOUT_SEC": "9223372037"}, "MILE_HTTP_READ_TIMEOUT_SEC"},
		{"zero", map[string]string{"MILE_HTTP_IDLE_TIMEOUT_SEC": "0"}, "MILE_HTTP_IDLE_TIMEOUT_SEC"},
		{"empty", map[string]string{"MILE_HTTP_ADDR": ""}, "must not be empty"},
		{"unknown env", map[string]string{"MILE_ENV": "prod"}, "MILE_ENV"},
		{"unknown log", map[string]string{"MILE_LOG_LEVEL": "verbose"}, "MILE_LOG_LEVEL"},
		{"bad port", map[string]string{"MILE_HTTP_ADDR": "localhost:65536"}, "MILE_HTTP_ADDR"},
		{"file conflict", map[string]string{"MILE_DATABASE_URL": "postgres://localhost/mile", "MILE_DATABASE_URL_FILE": "secret"}, "mutually exclusive"},
		{"missing file", map[string]string{"MILE_METRICS_TOKEN_FILE": filepath.Join(t.TempDir(), "absent")}, "could not be read"},
		{"body limit", map[string]string{"MILE_HTTP_MAX_BODY_BYTES": "-1"}, "MILE_HTTP_MAX_BODY_BYTES"},
		{"public metrics", map[string]string{"MILE_HTTP_ADDR": ":8000"}, "MILE_METRICS_TOKEN"},
		{"not a database URL", map[string]string{"MILE_DATABASE_URL": "mysql://localhost/mile"}, "MILE_DATABASE_URL must be"},
		{"database URL without host", map[string]string{"MILE_DATABASE_URL": "postgres:///mile"}, "MILE_DATABASE_URL must be"},
		{"pool too small", map[string]string{"MILE_DATABASE_MAX_CONNS": "1"}, "MILE_DATABASE_MAX_CONNS"},
		{"pool too large", map[string]string{"MILE_DATABASE_MAX_CONNS": "101"}, "MILE_DATABASE_MAX_CONNS"},
		{"insecure setting misspelt", map[string]string{"MILE_DATABASE_ALLOW_INSECURE": "yes"}, "MILE_DATABASE_ALLOW_INSECURE"},
		{"pool not a number", map[string]string{"MILE_DATABASE_MAX_CONNS": "ten"}, "MILE_DATABASE_MAX_CONNS"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := load(lookupMap(withDatabase(tc.values)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestProductionRequiresIdentityAndMetricsProtection(t *testing.T) {
	values := withDatabase(map[string]string{"MILE_ENV": "production"})
	if _, err := load(lookupMap(values)); err == nil {
		t.Fatal("production defaults unexpectedly accepted")
	}
	values["MILE_APP_DOMAIN"] = "mile.example.org"
	values["MILE_METRICS_TOKEN"] = strings.Repeat("x", 32)
	values["MILE_HTTP_ADDR"] = ":8000"
	if _, err := load(lookupMap(values)); err != nil {
		t.Fatal(err)
	}
}

func TestSecretsDoNotAppearInErrorsOrStructuredLogs(t *testing.T) {
	secret := "secret-that-must-not-be-logged"
	_, err := load(lookupMap(map[string]string{"MILE_DATABASE_URL": "://" + secret}))
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("unsafe validation error: %v", err)
	}
	c, err := load(lookupMap(map[string]string{"MILE_DATABASE_URL": "postgres://mile:" + secret + "@localhost/mile", "MILE_METRICS_TOKEN": secret}))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	slog.New(slog.NewJSONHandler(&output, nil)).Info("configuration", "config", c)
	if strings.Contains(output.String(), secret) || strings.Contains(output.String(), "postgres://") {
		t.Fatal("configuration leaked secrets into logs")
	}
}

func TestSecretFileBounds(t *testing.T) {
	for _, data := range []string{"\r\n", strings.Repeat("x", 65537)} {
		path := filepath.Join(t.TempDir(), "secret")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := load(lookupMap(withDatabase(map[string]string{"MILE_METRICS_TOKEN_FILE": path}))); err == nil {
			t.Fatal("invalid secret file accepted")
		}
	}
}

func TestPublicBindingWithoutTokenSaysHowToFix(t *testing.T) {
	_, err := load(lookupMap(withDatabase(map[string]string{"MILE_HTTP_ADDR": "0.0.0.0:8000"})))
	if err == nil {
		t.Fatal("a public bind without a metrics token was accepted")
	}
	for _, want := range []string{"MILE_METRICS_TOKEN_FILE", "openssl rand -hex 32"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not say %q", err, want)
		}
	}
}

func TestUnixSocketDatabaseURL(t *testing.T) {
	c, err := load(lookupMap(map[string]string{"MILE_DATABASE_URL": "postgres://mile_app@/mile?host=/var/run/postgresql"}))
	if err != nil {
		t.Fatalf("a Unix-socket URL must be accepted: %v", err)
	}
	if c.DatabaseURL != "postgres://mile_app@/mile?host=/var/run/postgresql" {
		t.Fatalf("unexpected URL %q", c.DatabaseURL)
	}
}

func TestMigrateReadsOnlyItsOwnSettings(t *testing.T) {
	// The container image listens on 0.0.0.0 and has no metrics token; neither
	// may stop a migration, and the application's URL is not the migrator's.
	c, err := loadMigrate(lookupMap(map[string]string{
		"MILE_DATABASE_MIGRATOR_URL": "postgres://mile_migrator@localhost/mile",
		"MILE_DATABASE_URL":          testDatabaseURL,
		"MILE_HTTP_ADDR":             "0.0.0.0:8000",
		"MILE_LOG_LEVEL":             "warn",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.DatabaseURL != "postgres://mile_migrator@localhost/mile" || c.LogLevel != slog.LevelWarn || c.Env != "development" {
		t.Fatalf("unexpected migrate configuration: %#v", c)
	}
}

func TestInsecureDatabaseIsRefusedUnlessAccepted(t *testing.T) {
	for _, tc := range []struct {
		values map[string]string
		want   bool
	}{
		{nil, false},
		{map[string]string{"MILE_DATABASE_ALLOW_INSECURE": "false"}, false},
		{map[string]string{"MILE_DATABASE_ALLOW_INSECURE": "true"}, true},
	} {
		values := withDatabase(tc.values)
		values["MILE_DATABASE_MIGRATOR_URL"] = "postgres://mile_migrator@localhost/mile"
		c, err := load(lookupMap(values))
		m, migrateErr := loadMigrate(lookupMap(values))
		if err != nil || migrateErr != nil || c.DatabaseAllowInsecure != tc.want || m.DatabaseAllowInsecure != tc.want {
			t.Errorf("%v: serve %v (%v), migrate %v (%v); want %v", tc.values, c.DatabaseAllowInsecure, err, m.DatabaseAllowInsecure, migrateErr, tc.want)
		}
	}
	if _, err := loadMigrate(lookupMap(map[string]string{
		"MILE_DATABASE_MIGRATOR_URL": "postgres://mile_migrator@localhost/mile", "MILE_DATABASE_ALLOW_INSECURE": "TRUE",
	})); err == nil {
		t.Error("migrate accepted a value that is neither true nor false")
	}
}

func TestMigrateRequiresTheMigratorURL(t *testing.T) {
	_, err := loadMigrate(lookupMap(map[string]string{"MILE_DATABASE_URL": testDatabaseURL}))
	if err == nil || !strings.Contains(err.Error(), "MILE_DATABASE_MIGRATOR_URL") || !strings.Contains(err.Error(), "mile_migrator") {
		t.Fatalf("want an error naming MILE_DATABASE_MIGRATOR_URL and mile_migrator, got %v", err)
	}
	_, err = loadMigrate(lookupMap(map[string]string{"MILE_DATABASE_MIGRATOR_URL": "://private-secret"}))
	if err == nil || strings.Contains(err.Error(), "private-secret") {
		t.Fatalf("unsafe validation error: %v", err)
	}
	var output bytes.Buffer
	c := MigrateConfig{Env: "test", DatabaseURL: "postgres://mile_migrator:private-secret@localhost/mile"}
	slog.New(slog.NewJSONHandler(&output, nil)).Info("configuration", "config", c)
	if strings.Contains(output.String(), "private-secret") {
		t.Fatal("migrate configuration leaked its URL into logs")
	}
}

func TestSetupSecret(t *testing.T) {
	secret := strings.Repeat("s", 32)
	c, err := load(lookupMap(withDatabase(map[string]string{"MILE_SETUP_SECRET": secret})))
	if err != nil || c.SetupSecret != secret {
		t.Fatalf("a good secret was refused: %v", err)
	}
	for _, bad := range []string{strings.Repeat("s", 31), strings.Repeat("s", 32) + " x"} {
		_, err := load(lookupMap(withDatabase(map[string]string{"MILE_SETUP_SECRET": bad})))
		if err == nil || !strings.Contains(err.Error(), "MILE_SETUP_SECRET must be") || strings.Contains(err.Error(), bad) {
			t.Errorf("a secret of %d characters: err %v", len(bad), err)
		}
	}
	var logs bytes.Buffer
	slog.New(slog.NewTextHandler(&logs, nil)).Info("config", "config", c)
	if strings.Contains(logs.String(), secret) {
		t.Error("the setup secret is in the log")
	}
}

func TestTrustedProxies(t *testing.T) {
	for list, want := range map[string]string{
		"10.0.0.5":                        "[10.0.0.5/32]",
		" 10.0.0.5 , 10.42.7.1/16,":       "[10.0.0.5/32 10.42.0.0/16]",
		"::ffff:10.0.0.5, fd00::1/8, ::1": "[10.0.0.5/32 fd00::/8 ::1/128]",
	} {
		c, err := load(lookupMap(withDatabase(map[string]string{"MILE_TRUSTED_PROXIES": list})))
		if got := fmt.Sprint(c.TrustedProxies); err != nil || got != want {
			t.Errorf("%q: %s, err %v; want %s", list, got, err, want)
		}
	}
	for _, bad := range []string{"proxy.example.org", "10.0.0.5 10.0.0.6", "10.0.0.0/33", "0.0.0.0/0", "10.0.0.5, ::/0"} {
		if _, err := load(lookupMap(withDatabase(map[string]string{"MILE_TRUSTED_PROXIES": bad}))); err == nil || !strings.Contains(err.Error(), "MILE_TRUSTED_PROXIES must be") {
			t.Errorf("%q: err %v; want a refusal", bad, err)
		}
	}
}
