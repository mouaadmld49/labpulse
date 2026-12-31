// Package transport carries messages from the agent to the server. The agent
// always starts the connection and never listens.
package transport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"

	"labpulse/internal/protocol"
)

// StatusError is an answer other than 2xx.
type StatusError struct {
	Status int
	Code   string
}

func (e *StatusError) Error() string { return fmt.Sprintf("server answered %d %s", e.Status, e.Code) }

// Permanent tells that sending the same message again is useless.
func Permanent(err error) bool {
	var s *StatusError
	return errors.As(err, &s) && s.Status >= 400 && s.Status < 500 &&
		s.Status != http.StatusUnauthorized && s.Status != http.StatusRequestTimeout && s.Status != http.StatusTooManyRequests
}

// Unauthorized tells that the server does not accept this agent any more.
func Unauthorized(err error) bool {
	var s *StatusError
	return errors.As(err, &s) && s.Status == http.StatusUnauthorized
}

// Backoff returns the wait before a new attempt: random(0, min(5 min, 1 s x 2^attempt)).
// Full randomness stops every computer from coming back at the same moment.
func Backoff(attempt int, random func(int64) int64) time.Duration {
	limit := 5 * time.Minute
	if attempt < 9 { // 2^9 s is more than 5 minutes
		limit = min(limit, time.Second<<attempt)
	}
	return time.Duration(random(int64(limit) + 1))
}

// RandomBackoff is Backoff with real randomness.
func RandomBackoff(attempt int) time.Duration {
	return Backoff(attempt, rand.Int64N) //nolint:gosec // spreading load needs no secrecy.
}

// Client talks to one server.
type Client struct {
	base   string
	secret string
	http   *http.Client
	// Observe is called after each request. Used by the simulator.
	Observe func(path string, d time.Duration, err error)
}

// NewClient checks the address. caPEM is the authority accepted for this server;
// empty means the system's authorities.
func NewClient(server, secret string, caPEM []byte) (*Client, error) {
	u, err := url.Parse(server)
	if err != nil || u.Scheme != "https" || u.Host == "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("l'adresse du serveur ressemble à https://192.168.1.10:8443")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if len(caPEM) > 0 {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caPEM) {
			return nil, errors.New("unreadable certificate authority")
		}
		cfg = pinned(pool, u.Hostname())
	}
	return newClient(u, secret, cfg), nil
}

func newClient(u *url.URL, secret string, cfg *tls.Config) *Client {
	return &Client{
		base: "https://" + u.Host, secret: secret,
		http: &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: cfg, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second,
				IdleConnTimeout: 90 * time.Second, MaxIdleConnsPerHost: 1,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// pinned accepts only certificates signed by the server's own authority, for the
// expected address. The dates are judged inside the certificate's own validity:
// a computer with a dead battery believes it is 2015, and must still be able to
// connect to learn the time. See docs/adr/0005.
func pinned(pool *x509.CertPool, host string) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // replaced by VerifyConnection below.
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("no server certificate")
			}
			leaf := cs.PeerCertificates[0]
			opts := x509.VerifyOptions{Roots: pool, Intermediates: x509.NewCertPool(), DNSName: host, CurrentTime: time.Now()}
			if opts.CurrentTime.Before(leaf.NotBefore) || opts.CurrentTime.After(leaf.NotAfter) {
				opts.CurrentTime = leaf.NotBefore.Add(leaf.NotAfter.Sub(leaf.NotBefore) / 2)
			}
			for _, c := range cs.PeerCertificates[1:] {
				opts.Intermediates.AddCert(c)
			}
			_, err := leaf.Verify(opts)
			return err
		},
	}
}

// FetchCA downloads the server's authority and checks it against the fingerprint
// contained in the enrolment key. The download itself is not trusted.
func FetchCA(ctx context.Context, server, fingerprint string) ([]byte, error) {
	c, err := NewClient(server, "", nil)
	if err != nil {
		return nil, err
	}
	c.http.Transport.(*http.Transport).TLSClientConfig = &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // the content is checked by its SHA-256.
	}
	defer c.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+protocol.PathCA, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(body)
	if res.StatusCode != http.StatusOK || block == nil {
		return nil, errors.New("the server gives no certificate authority")
	}
	sum := sha256.Sum256(block.Bytes)
	if base64.RawURLEncoding.EncodeToString(sum[:]) != fingerprint {
		return nil, errors.New("ce serveur n'est pas celui qui a créé la clé : installation refusée")
	}
	return pem.EncodeToMemory(block), nil
}

// Close ends idle connections.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// Post sends in as JSON and reads the answer in out, which may be nil.
func (c *Client) Post(ctx context.Context, path string, in, out any) (err error) {
	if c.Observe != nil {
		start := time.Now()
		defer func() { c.Observe(path, time.Since(start), err) }()
	}
	req, err := c.request(ctx, path, in)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var problem struct {
			Code string `json:"code"`
		}
		if strings.HasPrefix(res.Header.Get("Content-Type"), "application/problem+json") {
			_ = json.Unmarshal(answer, &problem)
		}
		return &StatusError{res.StatusCode, problem.Code}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(answer, out)
}

func (c *Client) request(ctx context.Context, path string, in any) (*http.Request, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	return req, nil
}

// Download writes a file to to, without keeping it in memory. A file larger than
// maxBytes is an error.
func (c *Client) Download(ctx context.Context, path string, to io.Writer, maxBytes int64) error {
	req, err := c.request(ctx, path, struct{}{})
	if err != nil {
		return err
	}
	slow := *c.http // several megabytes, on a weak Wi-Fi
	slow.Timeout = 10 * time.Minute
	res, err := slow.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return &StatusError{res.StatusCode, ""}
	}
	n, err := io.Copy(to, io.LimitReader(res.Body, maxBytes+1))
	if err == nil && n > maxBytes {
		err = errors.New("file larger than announced")
	}
	return err
}
