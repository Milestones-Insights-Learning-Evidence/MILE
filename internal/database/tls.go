package database

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"

	"github.com/jackc/pgx/v5/pgconn"
)

// CheckVerifiedTLS returns an error unless every server the URL can reach is
// either on this machine or authenticated the way sslmode=verify-full does it:
// the certificate must come from a trusted authority and carry the host name
// in the URL. Weaker modes encrypt the connection but accept an impostor
// (docs/threat-model.md, TM-1).
//
// It inspects the settings the driver will use, not the text of the URL, so
// PGSSLMODE, a second host and a fallback without TLS are all covered.
func CheckVerifiedTLS(databaseURL string) error {
	cfg, err := pgconn.ParseConfig(databaseURL)
	if err != nil {
		return urlError(databaseURL)
	}
	targets := []*pgconn.FallbackConfig{{Host: cfg.Host, Port: cfg.Port, TLSConfig: cfg.TLSConfig}}
	for _, t := range append(targets, cfg.Fallbacks...) {
		if !onThisMachine(t.Host, t.Port) && !verifiesServer(t.TLSConfig) {
			return fmt.Errorf("the connection to %q does not verify the server's identity", t.Host)
		}
	}
	return nil
}

func onThisMachine(host string, port uint16) bool {
	if network, _ := pgconn.NetworkAddress(host, port); network == "unix" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// verifiesServer reports whether crypto/tls itself checks the certificate chain
// and the host name. The driver turns that off for every mode but verify-full.
func verifiesServer(c *tls.Config) bool {
	return c != nil && !c.InsecureSkipVerify
}

// urlError explains why the driver refused a database URL. The driver's own
// error repeats the URL, which holds a password, so it is never passed on. A
// wrong sslrootcert is the likely mistake, so it is named.
func urlError(databaseURL string) error {
	if u, err := url.Parse(databaseURL); err == nil {
		if path := u.Query().Get("sslrootcert"); path != "" && path != "system" {
			pem, err := os.ReadFile(path)
			if err != nil {
				return errors.New("the certificate file named by sslrootcert in the database URL could not be read")
			}
			if !x509.NewCertPool().AppendCertsFromPEM(pem) {
				return errors.New("the file named by sslrootcert in the database URL holds no PEM certificate")
			}
		}
	}
	return errors.New("the database URL could not be parsed; check its parameters, such as sslmode")
}
