package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"labpulse/internal/server/platform"
)

// The __Host- prefix makes browsers refuse the cookie unless it is Secure, for
// the whole site and tied to this exact host.
const cookieName = "__Host-labpulse"

type principalKey struct{}

// HTTP exposes the auth module.
type HTTP struct {
	svc        *Service
	trustProxy bool
}

// NewHTTP builds the handlers.
func NewHTTP(svc *Service, trustProxy bool) *HTTP { return &HTTP{svc: svc, trustProxy: trustProxy} }

// Routes registers the module under /api/v1.
func (h *HTTP) Routes(r chi.Router) {
	r.Post("/auth/login", h.login)
	r.Group(func(r chi.Router) {
		r.Use(h.requireSession)
		r.Get("/auth/session", h.session)
		r.Post("/auth/logout", h.logout)
		r.Post("/auth/totp/setup", h.setupTOTP)
		r.Post("/auth/totp/enable", h.enableTOTP)
		r.Post("/auth/totp/verify", h.verifyTOTP)
	})
	// Every role has PermView: this only asks for a complete session.
	r.With(h.Require(PermView)).Post("/auth/password", h.changePassword)
	r.Group(func(r chi.Router) {
		r.Use(h.Require(PermManageUsers))
		r.Get("/users", h.listUsers)
		r.Post("/users", h.createUser)
		r.Patch("/users/{id}", h.updateUser)
	})
}

// requireSession accepts any valid session, even one waiting for a second factor.
func (h *HTTP) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(cookieName)
		if err != nil {
			platform.WriteProblem(w, http.StatusUnauthorized, "no_session", "")
			return
		}
		p, err := h.svc.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
	})
}

// Require protects routes: complete session and permission needed.
func (h *HTTP) Require(perm Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return h.requireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := principal(r)
			switch {
			case p.State != StateActive:
				platform.WriteProblem(w, http.StatusForbidden, string(p.State), "")
			case !p.User.Role.Can(perm):
				platform.WriteProblem(w, http.StatusForbidden, "forbidden", "")
			default:
				next.ServeHTTP(w, r)
			}
		}))
	}
}

// StillAllowed checks the session again, for a connection that stays open.
func (h *HTTP) StillAllowed(perm Permission) func(*http.Request) bool {
	return func(r *http.Request) bool {
		cookie, err := r.Cookie(cookieName)
		if err != nil {
			return false
		}
		p, err := h.svc.Authenticate(r.Context(), cookie.Value)
		return err == nil && p.State == StateActive && p.User.Role.Can(perm)
	}
}

// CurrentUser returns the person authenticated by Require.
func CurrentUser(ctx context.Context) User {
	p, _ := ctx.Value(principalKey{}).(Principal)
	return p.User
}

func principal(r *http.Request) Principal {
	p, _ := r.Context().Value(principalKey{}).(Principal)
	return p
}

type userJSON struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"displayName"`
	Role        Role      `json:"role"`
	TOTPEnabled bool      `json:"totpEnabled"`
	Disabled    bool      `json:"disabled"`
	CreatedAt   time.Time `json:"createdAt"`
}

func toJSON(u User) userJSON {
	return userJSON{u.ID, u.Email, u.DisplayName, u.Role, u.TOTPEnabled, u.Disabled, u.CreatedAt}
}

type sessionJSON struct {
	State SessionState `json:"state"`
	User  userJSON     `json:"user"`
}

func (h *HTTP) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	p, token, err := h.svc.Login(r.Context(), in.Email, in.Password, platform.ClientIP(r, h.trustProxy))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	setCookie(w, token)
	platform.WriteJSON(w, http.StatusOK, sessionJSON{p.State, toJSON(p.User)})
}

func (h *HTTP) session(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	platform.WriteJSON(w, http.StatusOK, sessionJSON{p.State, toJSON(p.User)})
}

func (h *HTTP) logout(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Logout(r.Context(), principal(r)); err != nil {
		h.fail(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTP) setupTOTP(w http.ResponseWriter, r *http.Request) {
	secret, uri, err := h.svc.SetupTOTP(r.Context(), principal(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]string{"secret": secret, "uri": uri})
}

type codeJSON struct {
	Code string `json:"code"`
}

func (h *HTTP) enableTOTP(w http.ResponseWriter, r *http.Request) {
	var in codeJSON
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	codes, token, err := h.svc.EnableTOTP(r.Context(), principal(r), in.Code)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	setCookie(w, token)
	platform.WriteJSON(w, http.StatusOK, map[string][]string{"recoveryCodes": codes})
}

func (h *HTTP) verifyTOTP(w http.ResponseWriter, r *http.Request) {
	var in codeJSON
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	p := principal(r)
	token, err := h.svc.VerifyTOTP(r.Context(), p, in.Code)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	setCookie(w, token)
	platform.WriteJSON(w, http.StatusOK, sessionJSON{StateActive, toJSON(p.User)})
}

func (h *HTTP) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current"`
		Next    string `json:"next"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	if err := h.svc.ChangePassword(r.Context(), principal(r), in.Current, in.Next); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTP) listUsers(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 100 {
			platform.WriteProblem(w, http.StatusBadRequest, "invalid_limit", "limit must be 1 to 100")
			return
		}
		limit = n
	}
	after, err := base64.RawURLEncoding.DecodeString(r.URL.Query().Get("cursor"))
	if err != nil {
		platform.WriteProblem(w, http.StatusBadRequest, "invalid_cursor", "")
		return
	}
	// One more row than asked tells whether another page exists.
	users, err := h.svc.ListUsers(r.Context(), string(after), int32(limit)+1) //nolint:gosec // limit <= 100
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := struct {
		Items      []userJSON `json:"items"`
		NextCursor *string    `json:"nextCursor"`
	}{Items: []userJSON{}}
	if len(users) > limit {
		users = users[:limit]
		next := base64.RawURLEncoding.EncodeToString([]byte(users[limit-1].Email))
		out.NextCursor = &next
	}
	for _, u := range users {
		out.Items = append(out.Items, toJSON(u))
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

func (h *HTTP) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email       string `json:"email"`
		DisplayName string `json:"displayName"`
		Role        Role   `json:"role"`
		Password    string `json:"password"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	actor := principal(r).User.ID
	user, err := h.svc.CreateUser(r.Context(), &actor, NewUser(in))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusCreated, toJSON(user))
}

func (h *HTTP) updateUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		h.fail(w, r, ErrNotFound)
		return
	}
	var in struct {
		DisplayName *string `json:"displayName"`
		Role        *Role   `json:"role"`
		Disabled    *bool   `json:"disabled"`
		Password    *string `json:"password"`
	}
	if !platform.ReadJSON(w, r, &in) {
		return
	}
	user, err := h.svc.UpdateUser(r.Context(), principal(r).User.ID, id, UserChange(in))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, toJSON(user))
}

func setCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/", MaxAge: int(sessionLifetime.Seconds()),
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}

var problems = []struct {
	err    error
	status int
	code   string
}{
	{ErrInvalidCredentials, http.StatusUnauthorized, "invalid_credentials"},
	{ErrNoSession, http.StatusUnauthorized, "no_session"},
	{ErrWrongPassword, http.StatusUnprocessableEntity, "wrong_password"},
	{ErrInvalidCode, http.StatusUnprocessableEntity, "invalid_code"},
	{ErrTooManyAttempts, http.StatusTooManyRequests, "too_many_attempts"},
	{ErrWrongState, http.StatusConflict, "wrong_state"},
	{ErrEmailTaken, http.StatusConflict, "email_taken"},
	{ErrOwnAccount, http.StatusConflict, "own_account"},
	{ErrNotFound, http.StatusNotFound, "not_found"},
	{ErrInvalidEmail, http.StatusUnprocessableEntity, "invalid_email"},
	{ErrInvalidName, http.StatusUnprocessableEntity, "invalid_name"},
	{ErrInvalidRole, http.StatusUnprocessableEntity, "invalid_role"},
	{ErrWeakPassword, http.StatusUnprocessableEntity, "weak_password"},
}

func (h *HTTP) fail(w http.ResponseWriter, r *http.Request, err error) {
	for _, p := range problems {
		if errors.Is(err, p.err) {
			if p.status == http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "900")
			}
			platform.WriteProblem(w, p.status, p.code, "")
			return
		}
	}
	platform.WriteInternalError(w, r, err)
}
