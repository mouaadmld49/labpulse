package server_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"
	"github.com/go-chi/chi/v5"

	"labpulse/internal/server"
	"labpulse/internal/server/auth"
	"labpulse/internal/server/platform"
	"labpulse/internal/server/platform/platformtest"
)

func TestMain(m *testing.M) { platformtest.Main(m) }

const password = "une phrase assez longue"

type env struct {
	db    *platform.DB
	app   *server.App
	clock *platformtest.Clock
	url   string
	spec  routers.Router
}

func setup(t *testing.T) *env {
	t.Helper()
	db, clock := platformtest.DB(t), platformtest.NewClock()
	app, err := server.New(db, clock, platform.Config{SecretKey: bytes.Repeat([]byte{7}, 32)})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(app.Handler)
	t.Cleanup(srv.Close)
	http.DefaultTransport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	return &env{db: db, app: app, clock: clock, url: srv.URL, spec: loadSpec(t)}
}

func loadSpec(t *testing.T) routers.Router {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	router, err := legacy.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	return router
}

func (e *env) user(t *testing.T, email string, role auth.Role) auth.User {
	t.Helper()
	u, err := e.app.Auth.CreateUser(t.Context(), nil, auth.NewUser{Email: email, DisplayName: "Test", Role: role, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// client behaves like one browser.
type client struct {
	t    *testing.T
	env  *env
	http *http.Client
}

func (e *env) client(t *testing.T) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, env: e, http: &http.Client{Jar: jar}}
}

// do sends a request, checks the response against openapi.yaml, and decodes it.
func (c *client) do(method, path string, body any, wantStatus int) map[string]any {
	c.t.Helper()
	var payload io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		payload = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.env.url+"/api/v1"+path, payload)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != wantStatus {
		c.t.Fatalf("%s %s: status %d, want %d: %s", method, path, res.StatusCode, wantStatus, raw)
	}
	c.checkContract(method, path, res, raw)
	out := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			c.t.Fatal(err)
		}
	}
	return out
}

func (c *client) checkContract(method, path string, res *http.Response, raw []byte) {
	c.t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, nil)
	route, params, err := c.env.spec.FindRoute(req)
	if err != nil {
		c.t.Fatalf("%s %s is not in openapi.yaml: %v", method, path, err)
	}
	err = openapi3filter.ValidateResponse(context.Background(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, Route: route, PathParams: params},
		Status:                 res.StatusCode, Header: res.Header, Body: io.NopCloser(bytes.NewReader(raw)),
	})
	if err != nil {
		c.t.Errorf("%s %s does not respect openapi.yaml: %v", method, path, err)
	}
}

func (c *client) login(email string) string {
	c.t.Helper()
	return c.do("POST", "/auth/login", map[string]string{"email": email, "password": password}, 200)["state"].(string)
}

// enrol completes two-factor setup and returns the secret and recovery codes.
func (c *client) enrol() (string, []any) {
	c.t.Helper()
	secret := c.do("POST", "/auth/totp/setup", nil, 200)["secret"].(string)
	out := c.do("POST", "/auth/totp/enable", map[string]string{"code": c.env.code(secret)}, 200)
	return secret, out["recoveryCodes"].([]any)
}

// code plays the part of the authenticator app.
func (e *env) code(secret string) string {
	key, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(e.clock.Now().Unix()/30))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	o := sum[19] & 15
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[o:o+4])&0x7fffffff%1_000_000)
}

func (e *env) admin(t *testing.T) (*client, auth.User) {
	t.Helper()
	u := e.user(t, "admin@ecole.ma", auth.RoleAdmin)
	c := e.client(t)
	c.login(u.Email)
	c.enrol()
	return c, u
}

func code(problem map[string]any) string { s, _ := problem["code"].(string); return s }

// Every route must be in the contract, and refuse a visitor unless listed here.
func TestEveryRouteIsDocumentedAndProtected(t *testing.T) {
	e := setup(t)
	public := map[string]bool{"POST /auth/login": true}
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			documented[method+" "+path] = true
		}
	}
	visitor := e.client(t)
	err = chi.Walk(e.app.Handler, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		path, isAPI := strings.CutPrefix(route, "/api/v1")
		if !isAPI {
			return nil
		}
		key := method + " " + path
		if !documented[key] {
			t.Errorf("%s is not in openapi.yaml", key)
		}
		delete(documented, key)
		if !public[key] {
			visitor.do(method, strings.NewReplacer("{id}", "018f0000-0000-7000-8000-000000000000", "{photo}", "018f0000-0000-7000-8000-000000000000").Replace(path), nil, 401)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range documented {
		t.Errorf("%s is documented but does not exist", key)
	}
}

func TestOnlyAdministratorsManageUsers(t *testing.T) {
	e := setup(t)
	for _, role := range []auth.Role{auth.RoleManager, auth.RoleTechnician, auth.RoleDirection} {
		t.Run(string(role), func(t *testing.T) {
			u := e.user(t, string(role)+"@ecole.ma", role)
			c := e.client(t)
			if state := c.login(u.Email); state != "active" {
				t.Fatalf("state %s", state)
			}
			for _, r := range [][2]string{{"GET", "/users"}, {"POST", "/users"}, {"PATCH", "/users/" + u.ID.String()}} {
				if got := code(c.do(r[0], r[1], map[string]string{"role": "admin"}, 403)); got != "forbidden" {
					t.Errorf("%v: %s", r, got)
				}
			}
		})
	}
	t.Run("admin", func(t *testing.T) {
		c, _ := e.admin(t)
		c.do("GET", "/users", nil, 200)
	})
}

func TestAdministratorSignIn(t *testing.T) {
	e := setup(t)
	u := e.user(t, "admin@ecole.ma", auth.RoleAdmin)
	c := e.client(t)
	if s := c.login("  ADMIN@ecole.ma"); s != "totp_setup_required" {
		t.Fatalf("first sign-in: %s", s)
	}
	if got := code(c.do("GET", "/users", nil, 403)); got != "totp_setup_required" {
		t.Errorf("before setup: %s", got)
	}
	c.do("POST", "/auth/totp/enable", map[string]string{"code": "000000"}, 409) // no secret yet
	secret, recovery := c.enrol()
	c.do("GET", "/users", nil, 200)
	c.do("POST", "/auth/totp/setup", nil, 409) // cannot be replaced silently

	c.do("POST", "/auth/logout", nil, 204)
	c.do("GET", "/auth/session", nil, 401)

	if s := c.login(u.Email); s != "totp_required" {
		t.Fatalf("second sign-in: %s", s)
	}
	if got := code(c.do("GET", "/users", nil, 403)); got != "totp_required" {
		t.Errorf("before the code: %s", got)
	}
	verify := func(value string, status int) {
		t.Helper()
		c.do("POST", "/auth/totp/verify", map[string]string{"code": value}, status)
	}
	verify(e.code(secret), 422) // already used during setup
	e.clock.Advance(time.Minute)
	verify(e.code(secret), 200)
	c.do("GET", "/users", nil, 200)

	// A recovery code works once.
	c.login(u.Email)
	verify(strings.ToLower(recovery[0].(string)), 200)
	c.login(u.Email)
	verify(recovery[0].(string), 422)
	verify(recovery[1].(string), 200)

	// The command line unlocks somebody who lost everything, and ends sessions.
	if err := e.app.Auth.ResetTOTP(t.Context(), u.Email); err != nil {
		t.Fatal(err)
	}
	c.do("GET", "/auth/session", nil, 401)
	if s := c.login(u.Email); s != "totp_setup_required" {
		t.Errorf("after reset: %s", s)
	}
}

func TestLoginFailuresLookTheSame(t *testing.T) {
	e := setup(t)
	admin, _ := e.admin(t)
	off := e.user(t, "off@ecole.ma", auth.RoleManager)
	admin.do("PATCH", "/users/"+off.ID.String(), map[string]bool{"disabled": true}, 200)
	for name, in := range map[string]map[string]string{
		"wrong password": {"email": "admin@ecole.ma", "password": "mauvais"},
		"unknown":        {"email": "personne@ecole.ma", "password": password},
		"disabled":       {"email": off.Email, "password": password},
		"not an email":   {"email": "x", "password": password},
	} {
		if got := code(e.client(t).do("POST", "/auth/login", in, 401)); got != "invalid_credentials" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := setup(t)
	u := e.user(t, "chef@ecole.ma", auth.RoleManager)
	c := e.client(t)
	for range 5 {
		c.do("POST", "/auth/login", map[string]string{"email": u.Email, "password": "mauvais"}, 401)
	}
	good := map[string]string{"email": u.Email, "password": password}
	c.do("POST", "/auth/login", good, 429)
	e.clock.Advance(15 * time.Minute)
	c.do("POST", "/auth/login", good, 200)
}

func TestCodeRateLimit(t *testing.T) {
	e := setup(t)
	c, u := e.admin(t)
	for range 5 {
		// A new sign-in must not give new attempts.
		c.login(u.Email)
		c.do("POST", "/auth/totp/verify", map[string]string{"code": "000000"}, 422)
	}
	c.login(u.Email)
	c.do("POST", "/auth/totp/verify", map[string]string{"code": "000000"}, 429)
}

func TestSessionExpiry(t *testing.T) {
	e := setup(t)
	u := e.user(t, "chef@ecole.ma", auth.RoleManager)
	c := e.client(t)
	c.login(u.Email)
	for range 7 { // regular use for 10 h 30
		e.clock.Advance(90 * time.Minute)
		c.do("GET", "/auth/session", nil, 200)
	}
	e.clock.Advance(90 * time.Minute)
	c.do("GET", "/auth/session", nil, 401) // 12 h in total

	c.login(u.Email)
	e.clock.Advance(2 * time.Hour)
	c.do("GET", "/auth/session", nil, 401) // idle
	if n, err := e.app.Auth.CleanSessions(t.Context()); err != nil || n != 2 {
		t.Errorf("cleaned %d, %v", n, err)
	}
}

func TestUserManagement(t *testing.T) {
	e := setup(t)
	c, admin := e.admin(t)
	in := map[string]string{"email": "Tech@ecole.ma", "displayName": "تقني الصيانة", "role": "technician", "password": password}
	created := c.do("POST", "/users", in, 201)
	id := created["id"].(string)
	if created["email"] != "tech@ecole.ma" || created["displayName"] != "تقني الصيانة" {
		t.Errorf("created %v", created)
	}
	c.do("POST", "/users", in, 409)
	for field, bad := range map[string]string{"email": "x", "displayName": " ", "role": "root", "password": "court"} {
		wrong := map[string]string{"email": "autre@ecole.ma", "displayName": "A", "role": "manager", "password": password}
		wrong[field] = bad
		c.do("POST", "/users", wrong, 422)
	}

	tech := e.client(t)
	tech.login("tech@ecole.ma")
	c.do("PATCH", "/users/"+id, map[string]string{"displayName": "Karim"}, 200)
	tech.do("GET", "/auth/session", nil, 200) // a new name keeps the session
	c.do("PATCH", "/users/"+id, map[string]bool{"disabled": true}, 200)
	tech.do("GET", "/auth/session", nil, 401)

	own := "/users/" + admin.ID.String()
	c.do("PATCH", own, map[string]bool{"disabled": true}, 409)
	c.do("PATCH", own, map[string]string{"role": "direction"}, 409)
	c.do("PATCH", own, map[string]string{"displayName": "Chef"}, 200)
	c.do("PATCH", "/users/018f0000-0000-7000-8000-000000000000", map[string]bool{"disabled": true}, 404)

	first := c.do("GET", "/users?limit=1", nil, 200)
	second := c.do("GET", "/users?limit=1&cursor="+url.QueryEscape(first["nextCursor"].(string)), nil, 200)
	if second["nextCursor"] != nil || len(second["items"].([]any)) != 1 {
		t.Errorf("second page %v", second)
	}

	var actions []string
	err := e.db.Conn(t.Context()).QueryRow(t.Context(), `SELECT array_agg(action ORDER BY id) FROM audit_log`).Scan(&actions)
	if err != nil {
		t.Fatal(err)
	}
	want := "user.created totp.enabled user.created user.updated user.updated user.updated"
	if got := strings.Join(actions, " "); got != want {
		t.Errorf("audit log: %s", got)
	}
}

func TestCrossSiteWritesAreRefused(t *testing.T) {
	e := setup(t)
	for header, value := range map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"} {
		req, _ := http.NewRequestWithContext(t.Context(), "POST", e.url+"/api/v1/auth/logout", nil)
		req.Header.Set(header, value)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != 403 {
			t.Errorf("%s: status %d", header, res.StatusCode)
		}
	}
}

func TestSessionCookieFlags(t *testing.T) {
	e := setup(t)
	u := e.user(t, "chef@ecole.ma", auth.RoleManager)
	body := strings.NewReader(`{"email":"` + u.Email + `","password":"` + password + `"}`)
	res, err := http.Post(e.url+"/api/v1/auth/login", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	c := res.Cookies()[0]
	if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
		t.Errorf("cookie %v", c)
	}
}

func TestSecretsAreNotReadableInDatabase(t *testing.T) {
	e := setup(t)
	u := e.user(t, "admin@ecole.ma", auth.RoleAdmin)
	c := e.client(t)
	c.login(u.Email)
	secret, _ := c.enrol()
	raw, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	var stored []byte
	var hash string
	err := e.db.Conn(t.Context()).QueryRow(t.Context(), `SELECT totp_secret, password_hash FROM users`).Scan(&stored, &hash)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, raw) || !strings.HasPrefix(hash, "$argon2id$") {
		t.Error("secret stored in clear")
	}
}
