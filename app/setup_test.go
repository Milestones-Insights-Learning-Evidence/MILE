package app

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/database"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/dbtest"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/setup"
)

// Each start tells the operator what setup needs from them, never the secret.
func TestStartupSaysWhatSetupNeeds(t *testing.T) {
	test := dbtest.New(t)
	ctx := dbtest.Context(t)
	owner, err := database.Connect(ctx, test.Migrator)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close(ctx)
	if _, _, err := database.Migrate(ctx, owner, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(ctx, test.App, database.PoolOptions{MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	secret := strings.Repeat("s", 32)
	report := func(secret string) string {
		var logs bytes.Buffer
		if err := reportSetup(ctx, setup.New(db, secret), slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
			t.Fatal(err)
		}
		return logs.String()
	}
	check := func(got, want string) {
		t.Helper()
		if !strings.Contains(got, want) || strings.Contains(got, secret) {
			t.Errorf("log %q; want %q and no secret", got, want)
		}
	}
	check(report(""), "openssl rand -hex 32")
	check(report(secret), "waiting for its first administrator")
	if err := setup.New(db, secret).CreateAdministrator(ctx, secret, setup.Administrator{
		Name: "Mona", Email: "mona@acme.test", Password: "correct horse battery",
	}); err != nil {
		t.Fatal(err)
	}
	check(report(secret), "can be removed")
	if got := report(""); got != "" {
		t.Errorf("a finished setup and no secret logged %q; want nothing", got)
	}
}
