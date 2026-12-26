package database

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// clearPGEnv removes the PG* variables the driver reads besides the URL.
func clearPGEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"PGSSLMODE", "PGSSLROOTCERT", "PGHOST", "PGSSLNEGOTIATION", "PGSERVICE", "PGTARGETSESSIONATTRS"} {
		t.Setenv(name, "")
	}
}

func TestCheckVerifiedTLS(t *testing.T) {
	clearPGEnv(t)
	ca := url.QueryEscape(writeCA(t))
	for _, tc := range []struct {
		name, url string
		ok        bool
	}{
		{"verify-full", "postgres://mile_app@db.example/mile?sslmode=verify-full", true},
		{"verify-full with a private authority", "postgres://mile_app@db.example/mile?sslmode=verify-full&sslrootcert=" + ca, true},
		{"system authorities imply verify-full", "postgres://mile_app@db.example/mile?sslrootcert=system", true},
		{"no sslmode", "postgres://mile_app@db.example/mile", false},
		{"disable", "postgres://mile_app@db.example/mile?sslmode=disable", false},
		{"allow", "postgres://mile_app@db.example/mile?sslmode=allow", false},
		{"prefer", "postgres://mile_app@db.example/mile?sslmode=prefer", false},
		{"require", "postgres://mile_app@db.example/mile?sslmode=require", false},
		{"require with an authority checks no name", "postgres://mile_app@db.example/mile?sslmode=require&sslrootcert=" + ca, false},
		{"verify-ca", "postgres://mile_app@db.example/mile?sslmode=verify-ca&sslrootcert=" + ca, false},
		{"a private address is still a network", "postgres://mile_app@10.0.0.5/mile?sslmode=disable", false},
		{"loopback name", "postgres://mile_app@localhost/mile?sslmode=disable", true},
		{"loopback IPv4", "postgres://mile_app@127.0.0.1/mile", true},
		{"loopback IPv6", "postgres://mile_app@[::1]/mile", true},
		{"Unix socket", "postgres://mile_app@/mile?host=/var/run/postgresql", true},
		{"a host parameter overrides the authority", "postgres://mile_app@localhost/mile?host=db.example&sslmode=disable", false},
		{"a second host over the network", "postgres://mile_app@localhost,db.example/mile?sslmode=disable", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := CheckVerifiedTLS(tc.url); (err == nil) != tc.ok {
				t.Fatalf("err = %v; want accepted = %v", err, tc.ok)
			}
		})
	}
}

func TestCheckVerifiedTLSReadsTheDriverEnvironment(t *testing.T) {
	clearPGEnv(t)
	t.Setenv("PGSSLMODE", "verify-full")
	if err := CheckVerifiedTLS("postgres://mile_app@db.example/mile"); err != nil {
		t.Fatalf("PGSSLMODE=verify-full applies when the URL has no sslmode: %v", err)
	}
	if err := CheckVerifiedTLS("postgres://mile_app@db.example/mile?sslmode=require"); err == nil {
		t.Fatal("the URL's weaker sslmode wins over PGSSLMODE, so it must be refused")
	}
}

func TestDatabaseURLErrorsNameTheCauseWithoutThePassword(t *testing.T) {
	clearPGEnv(t)
	notPEM := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(notPEM, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	const base = "postgres://mile_app:private-secret@db.example/mile?sslmode="
	for _, tc := range []struct{ url, want string }{
		{base + "verify-full&sslrootcert=" + url.QueryEscape(filepath.Join(t.TempDir(), "absent.crt")), "could not be read"},
		{base + "verify-full&sslrootcert=" + url.QueryEscape(notPEM), "no PEM certificate"},
		{base + "verify_full", "sslmode"},
	} {
		_, openErr := Open(context.Background(), tc.url, PoolOptions{MaxConns: 2})
		_, connectErr := Connect(context.Background(), tc.url)
		for _, err := range []error{CheckVerifiedTLS(tc.url), openErr, connectErr} {
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-secret") {
				t.Errorf("err = %v; want one containing %q and no password", err, tc.want)
			}
		}
	}
}

// writeCA writes a self-signed certificate and returns its path.
func writeCA(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "MILE test CA"},
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
