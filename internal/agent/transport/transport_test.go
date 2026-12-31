package transport

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"labpulse/internal/protocol"
)

func TestBackoff(t *testing.T) {
	highest := func(n int64) int64 { return n - 1 }
	for attempt, want := range map[int]time.Duration{
		0: time.Second, 1: 2 * time.Second, 5: 32 * time.Second, 8: 256 * time.Second, 9: 5 * time.Minute, 1000: 5 * time.Minute,
	} {
		if got := Backoff(attempt, highest); got != want {
			t.Errorf("attempt %d: at most %v, want %v", attempt, got, want)
		}
	}
	if Backoff(3, func(int64) int64 { return 0 }) != 0 {
		t.Error("the wait must be able to be 0")
	}
}

type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pem  []byte
}

func newAuthority(t *testing.T) authority {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().AddDate(-5, 0, 0), NotAfter: time.Now().AddDate(5, 0, 0), KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	return authority{cert, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

// server answers over TLS with a certificate valid around the given moment.
func (a authority) server(t *testing.T, around time.Time, ip string, ca authority) *httptest.Server {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), NotBefore: around.Add(-6 * time.Hour), NotAfter: around.Add(6 * time.Hour),
		IPAddresses: []net.IP{net.ParseIP(ip)}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, a.cert, &key.PublicKey, a.key)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == protocol.PathCA {
			_, _ = w.Write(ca.pem)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	s.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}

func post(t *testing.T, url string, ca []byte) error {
	t.Helper()
	c, err := NewClient(url, "secret", ca)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.Post(t.Context(), "/", struct{}{}, nil)
}

func TestServerCertificate(t *testing.T) {
	ours, other := newAuthority(t), newAuthority(t)
	now := time.Now()
	if err := post(t, ours.server(t, now, "127.0.0.1", ours).URL, ours.pem); err != nil {
		t.Errorf("normal case: %v", err)
	}
	// Same thing as a computer whose clock is wrong by three years.
	if err := post(t, ours.server(t, now.AddDate(3, 0, 0), "127.0.0.1", ours).URL, ours.pem); err != nil {
		t.Errorf("computer with a dead battery: %v", err)
	}
	if post(t, other.server(t, now, "127.0.0.1", ours).URL, ours.pem) == nil {
		t.Error("another authority must be refused")
	}
	if post(t, ours.server(t, now, "10.0.0.1", ours).URL, ours.pem) == nil {
		t.Error("a certificate for another address must be refused")
	}
	if post(t, ours.server(t, now, "127.0.0.1", ours).URL, nil) == nil {
		t.Error("without a pinned authority, only public ones are accepted")
	}
}

func TestFetchCA(t *testing.T) {
	ours, attacker := newAuthority(t), newAuthority(t)
	sum := sha256.Sum256(ours.cert.Raw)
	fingerprint := base64.RawURLEncoding.EncodeToString(sum[:])
	got, err := FetchCA(context.Background(), ours.server(t, time.Now(), "127.0.0.1", ours).URL, fingerprint)
	if err != nil || string(got) != string(ours.pem) {
		t.Errorf("got %v", err)
	}
	if _, err := FetchCA(context.Background(), attacker.server(t, time.Now(), "127.0.0.1", attacker).URL, fingerprint); err == nil {
		t.Error("a server with another authority must be refused")
	}
}

func TestNewClientRefusesOtherAddresses(t *testing.T) {
	for _, bad := range []string{"", "http://10.0.0.1", "10.0.0.1:8443", "https://10.0.0.1/path"} {
		if _, err := NewClient(bad, "", nil); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestDownloadStopsAtTheAnnouncedSize(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, "secret", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := c.Download(t.Context(), "/program", &out, 10); err != nil || out.String() != "0123456789" {
		t.Errorf("got %q, %v", out.String(), err)
	}
	if err := c.Download(t.Context(), "/program", io.Discard, 9); err == nil {
		t.Error("a larger file must be an error")
	}
	c.secret = "other"
	if err := c.Download(t.Context(), "/program", io.Discard, 10); !Unauthorized(err) {
		t.Errorf("got %v", err)
	}
}
