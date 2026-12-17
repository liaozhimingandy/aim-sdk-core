package core

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidCACert indicates tlsCaPem was supplied but contained no valid PEM certificate.
var ErrInvalidCACert = errors.New("core: invalid CA PEM")

// NewTLSConfig builds a TLS configuration from an optional root CA PEM bundle.
// Empty input keeps the Go system root pool (returns nil, nil).
// Non-empty input starts from the system pool and appends the supplied roots,
// so public and private CAs can coexist. Hostname and validity checks remain on.
func NewTLSConfig(caPEM string) (*tls.Config, error) {
	if strings.TrimSpace(caPEM) == "" {
		return nil, nil
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if ok := pool.AppendCertsFromPEM([]byte(caPEM)); !ok {
		return nil, fmt.Errorf("%w: no certificate blocks found", ErrInvalidCACert)
	}
	return &tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS12,
	}, nil
}
