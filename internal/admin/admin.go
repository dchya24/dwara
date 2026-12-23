// Package admin is the control-plane REST API behind the dashboard.
package admin

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dchya24/ai-gateway/internal/auth"
	"github.com/dchya24/ai-gateway/internal/crypt"
	"github.com/dchya24/ai-gateway/internal/obs"
	"github.com/dchya24/ai-gateway/internal/store"
)

type Options struct {
	Log          *slog.Logger
	Store        store.Repository
	Box          *crypt.Box
	Client       *http.Client
	Ring         *obs.Ring
	Proxies      auth.Proxies
	AdminToken   string // optional bearer token for automation
	AllowLocalUp bool
	// Testers checks a connection of a kind that has no generic probe.
	Testers map[string]func(ctx context.Context, p store.Provider, c store.Connection) error
}

type Server struct {
	Options
	limiter *auth.Limiter
}

func New(o Options) *Server {
	if o.Testers == nil {
		o.Testers = map[string]func(context.Context, store.Provider, store.Connection) error{}
	}
	return &Server{Options: o, limiter: &auth.Limiter{Max: 5, Window: 15 * time.Minute}}
}

const (
	cookieName  = "agw_session"
	sessionLife = 7 * 24 * time.Hour
	maxBody     = 1 << 20
)

// Principal is the authenticated dashboard caller.
type Principal struct {
	User        store.User
	sessionHash string
}

func (p Principal) Admin() bool { return p.User.Role == "admin" }

// scope is the user filter for owned resources: 0 means everything.
func (p Principal) scope() int64 {
	if p.Admin() {
		return 0
	}
	return p.User.ID
}

type handler func(w http.ResponseWriter, r *http.Request, p Principal) (any, error)

type apiError struct {
	status int
	msg    string
}

func (e apiError) Error() string { return e.msg }

func bad(msg string) error { return apiError{400, msg} }

var (
	errForbidden = apiError{403, "forbidden"}
	errUnauth    = apiError{401, "not signed in"}
)

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	var ae apiError
	var um interface{ UserMessage() string }
	switch {
	case errors.As(err, &um):
		reply(w, 400, map[string]string{"error": um.UserMessage()})
	case errors.As(err, &ae):
		reply(w, ae.status, map[string]string{"error": ae.msg})
	case errors.Is(err, store.ErrNotFound):
		reply(w, 404, map[string]string{"error": "not found"})
	case strings.Contains(err.Error(), "UNIQUE constraint"):
		reply(w, 409, map[string]string{"error": "already exists"})
	case strings.Contains(err.Error(), "constraint"):
		reply(w, 400, map[string]string{"error": "invalid value"})
	default:
		s.Log.Error("admin request failed", "err", err)
		reply(w, 500, map[string]string{"error": "internal error"})
	}
}

func (s *Server) csrf(token string) string { return hex.EncodeToString(s.Box.HMAC("csrf:" + token)) }

func (s *Server) principal(r *http.Request) (Principal, error) {
	if b, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		if len(s.AdminToken) >= 16 && subtle.ConstantTimeCompare([]byte(b), []byte(s.AdminToken)) == 1 {
			id, err := s.Store.SystemUserID(r.Context())
			return Principal{User: store.User{ID: id, Username: "token", Role: "admin", Active: true}}, err
		}
		return Principal{}, errUnauth
	}
	ck, err := r.Cookie(cookieName)
	if err != nil {
		return Principal{}, errUnauth
	}
	h := auth.TokenHash(ck.Value)
	u, err := s.Store.SessionUser(r.Context(), h)
	if errors.Is(err, store.ErrNotFound) {
		return Principal{}, errUnauth
	}
	if err != nil {
		return Principal{}, err
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead &&
		subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(s.csrf(ck.Value))) != 1 {
		return Principal{}, apiError{403, "missing or invalid CSRF token"}
	}
	return Principal{User: u, sessionHash: h}, nil
}

func (s *Server) wrap(adminOnly bool, h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := s.principal(r)
		if err == nil && adminOnly && !p.Admin() {
			err = errForbidden
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		v, err := h(w, r, p)
		switch {
		case err != nil:
			s.fail(w, err)
		case v == handled:
		case v == nil:
			w.WriteHeader(http.StatusNoContent)
		default:
			reply(w, 200, v)
		}
	}
}

// handled marks responses the handler already wrote.
var handled = &struct{ done bool }{true}

// Admin lets other packages mount admin-only routes.
func (s *Server) Admin(h func(w http.ResponseWriter, r *http.Request) (any, error)) http.HandlerFunc {
	return s.wrap(true, func(w http.ResponseWriter, r *http.Request, _ Principal) (any, error) { return h(w, r) })
}

func decode(r *http.Request, v any) error {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		return apiError{415, "Content-Type must be application/json"}
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return bad("invalid JSON: " + err.Error())
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, bad("invalid id")
	}
	return id, nil
}
