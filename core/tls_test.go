package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type testPKI struct {
	caPEM     string
	caCert    *x509.Certificate
	caKey     *ecdsa.PrivateKey
	serverTLS *tls.Config
}

func newTestPKI(t *testing.T, dnsName string, notBefore, notAfter time.Time) *testPKI {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "AIM Test Root CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	caPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}))

	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: dnsName},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if net.ParseIP(dnsName) != nil {
		leafTmpl.IPAddresses = []net.IP{net.ParseIP(dnsName)}
	} else {
		leafTmpl.DNSNames = []string{dnsName}
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return &testPKI{
		caPEM: caPEM, caCert: caCert, caKey: caKey,
		serverTLS: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER}, PrivateKey: srvKey}}},
	}
}

func TestNewTLSConfigValidAndInvalid(t *testing.T) {
	if cfg, err := NewTLSConfig(""); err != nil || cfg != nil {
		t.Fatalf("empty PEM must keep system defaults: cfg=%v err=%v", cfg, err)
	}
	if _, err := NewTLSConfig("not a pem"); err == nil {
		t.Fatal("invalid PEM must fail")
	}
	pki := newTestPKI(t, "127.0.0.1", time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	cfg, err := NewTLSConfig(pki.caPEM)
	if err != nil || cfg == nil || cfg.RootCAs == nil || cfg.InsecureSkipVerify || cfg.MinVersion < tls.VersionTLS12 {
		t.Fatalf("valid CA config unexpected: cfg=%+v err=%v", cfg, err)
	}
}

func TestTLSConfigTrustDecisions(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name      string
		san       string
		notBefore time.Time
		notAfter  time.Time
		wantOK    bool
	}{
		{"correct CA", "127.0.0.1", now.Add(-time.Hour), now.Add(24 * time.Hour), true},
		{"hostname mismatch", "example.com", now.Add(-time.Hour), now.Add(24 * time.Hour), false},
		{"expired cert", "127.0.0.1", now.Add(-48 * time.Hour), now.Add(-time.Hour), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pki := newTestPKI(t, tc.san, tc.notBefore, tc.notAfter)
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
			srv.TLS = pki.serverTLS
			srv.StartTLS()
			defer srv.Close()

			cfg, err := NewTLSConfig(pki.caPEM)
			if err != nil {
				t.Fatal(err)
			}
			cli := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 3 * time.Second}
			resp, err := cli.Get(srv.URL)
			if tc.wantOK {
				if err != nil {
					t.Fatalf("expected success, got %v", err)
				}
				resp.Body.Close()
			} else if err == nil {
				resp.Body.Close()
				t.Fatalf("expected TLS rejection, got success")
			}
		})
	}
	t.Run("wrong CA", func(t *testing.T) {
		serverPKI := newTestPKI(t, "127.0.0.1", now.Add(-time.Hour), now.Add(time.Hour))
		otherPKI := newTestPKI(t, "127.0.0.1", now.Add(-time.Hour), now.Add(time.Hour))
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		srv.TLS = serverPKI.serverTLS
		srv.StartTLS()
		defer srv.Close()
		cfg, err := NewTLSConfig(otherPKI.caPEM)
		if err != nil {
			t.Fatal(err)
		}
		cli := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 3 * time.Second}
		if resp, err := cli.Get(srv.URL); err == nil {
			resp.Body.Close()
			t.Fatal("wrong CA must be rejected")
		} else if !strings.Contains(err.Error(), "certificate") {
			t.Fatalf("expected certificate error, got %v", err)
		}
	})
}
