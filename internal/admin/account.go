package admin

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/dchya24/ai-gateway/internal/auth"
	"github.com/dchya24/ai-gateway/internal/gateway"
	"github.com/dchya24/ai-gateway/internal/store"
)

const minPassword = 10

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9._@-]{2,64}$`)

func (s *Server) secureCookie(r *http.Request) bool {
	return r.TLS != nil || (s.Proxies.FromProxy(r) && r.Header.Get("X-Forwarded-Proto") == "https")
}

func (s *Server) session(u store.User, token string) map[string]any {
	return map[string]any{"user": u, "csrf_token": s.csrf(token)}
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := decode(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	ip := s.Proxies.ClientIP(r)
	subjects := []string{"ip:" + ip, "user:" + strings.ToLower(in.Username)}
	if !s.limiter.Allow(subjects...) {
		s.fail(w, apiError{429, "too many attempts, try again later"})
		return
	}
	u, err := s.Store.UserByName(r.Context(), in.Username)
	// Verify even for unknown users to keep timing flat.
	if !auth.VerifyPassword(u.PasswordHash, in.Password) || err != nil || !u.Active {
		s.Log.Warn("failed login", "username", in.Username, "ip", ip)
		s.fail(w, apiError{401, "wrong username or password"})
		return
	}
	s.limiter.Reset(subjects...)
	token := auth.RandomToken(32)
	expires := time.Now().Add(sessionLife)
	if err := s.Store.CreateSession(r.Context(), u.ID, auth.TokenHash(token), ip, r.UserAgent(), expires); err != nil {
		s.fail(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.secureCookie(r)})
	reply(w, 200, s.session(u, token))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true})
	return nil, s.Store.DeleteSession(r.Context(), p.sessionHash)
}

func (s *Server) me(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	ck, err := r.Cookie(cookieName)
	if err != nil {
		return map[string]any{"user": p.User}, nil
	}
	return s.session(p.User, ck.Value), nil
}

func (s *Server) password(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if p.sessionHash == "" {
		return nil, errForbidden
	}
	if !s.limiter.Allow("pw:" + p.User.Username) {
		return nil, apiError{429, "too many attempts, try again later"}
	}
	if !auth.VerifyPassword(p.User.PasswordHash, in.Current) {
		return nil, bad("current password is wrong")
	}
	if len(in.New) < minPassword {
		return nil, bad("password must be at least 10 characters")
	}
	p.User.PasswordHash = auth.HashPassword(in.New)
	if err := s.Store.SaveUser(r.Context(), &p.User); err != nil {
		return nil, err
	}
	return nil, s.Store.DeleteUserSessions(r.Context(), p.User.ID, p.sessionHash)
}

func (s *Server) listUsers(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	return s.Store.ListUsers(r.Context())
}

type userInput struct {
	Username     string   `json:"username"`
	Password     string   `json:"password"`
	Role         string   `json:"role"`
	Active       *bool    `json:"is_active"`
	ModelCeiling []string `json:"model_ceiling"`
}

func (in userInput) apply(u *store.User) error {
	if !usernameRe.MatchString(in.Username) {
		return bad("invalid username")
	}
	if in.Role != "admin" && in.Role != "viewer" {
		return bad("role must be admin or viewer")
	}
	u.Username, u.Role, u.ModelCeiling = in.Username, in.Role, in.ModelCeiling
	if in.Active != nil {
		u.Active = *in.Active
	}
	if in.Password != "" {
		if len(in.Password) < minPassword {
			return bad("password must be at least 10 characters")
		}
		u.PasswordHash = auth.HashPassword(in.Password)
	}
	return nil
}

func (s *Server) createUser(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	var in userInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Password == "" {
		return nil, bad("password is required")
	}
	u := store.User{Active: true}
	if err := in.apply(&u); err != nil {
		return nil, err
	}
	return u, s.Store.SaveUser(r.Context(), &u)
}

func (s *Server) lastAdmin(r *http.Request, id int64) error {
	n, err := s.Store.ActiveAdmins(r.Context(), id)
	if err == nil && n == 0 {
		return bad("at least one active admin is required")
	}
	return err
}

func (s *Server) updateUser(_ http.ResponseWriter, r *http.Request, _ Principal) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	u, err := s.Store.GetUser(r.Context(), id)
	if err != nil {
		return nil, err
	}
	var in userInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := in.apply(&u); err != nil {
		return nil, err
	}
	if u.Role != "admin" || !u.Active {
		if err := s.lastAdmin(r, id); err != nil {
			return nil, err
		}
	}
	if err := s.Store.SaveUser(r.Context(), &u); err != nil {
		return nil, err
	}
	if in.Password != "" || !u.Active {
		if err := s.Store.DeleteUserSessions(r.Context(), id, ""); err != nil {
			return nil, err
		}
	}
	return u, nil
}

func (s *Server) deleteUser(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	if id == p.User.ID {
		return nil, bad("you cannot delete yourself")
	}
	if err := s.lastAdmin(r, id); err != nil {
		return nil, err
	}
	return nil, s.Store.DeleteUser(r.Context(), id)
}

// ---- API keys ----

type keyInput struct {
	Name          string    `json:"name"`
	Models        []string  `json:"models"`
	Active        *bool     `json:"is_active"`
	RecordDetails bool      `json:"record_details"`
	ExpiresAt     time.Time `json:"expires_at"`
	UserID        int64     `json:"user_id"` // admin only, on create
}

// check enforces name and, for viewers, the admin-set model ceiling.
func (in keyInput) check(p Principal) error {
	if strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 {
		return bad("name is required (max 100 characters)")
	}
	for _, m := range in.Models {
		if strings.ContainsAny(m, "\r\n") {
			return bad("invalid model pattern")
		}
		if !p.Admin() && !gateway.Allowed(p.User.ModelCeiling, m) {
			return bad("model " + m + " is outside what you are allowed to use")
		}
	}
	return nil
}

func (s *Server) listKeys(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	return s.Store.ListKeys(r.Context(), p.scope())
}

func (s *Server) createKey(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	var in keyInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := in.check(p); err != nil {
		return nil, err
	}
	owner := p.User.ID
	if p.Admin() && in.UserID != 0 {
		owner = in.UserID
	}
	key, display := auth.GenerateKey()
	k := store.APIKey{UserID: owner, Name: in.Name, Prefix: display, Models: in.Models, RecordDetails: in.RecordDetails, ExpiresAt: in.ExpiresAt}
	if err := s.Store.CreateKey(r.Context(), &k, auth.HashKey(s.Box, key)); err != nil {
		return nil, err
	}
	// The only time the plaintext is ever returned.
	return map[string]any{"key": key, "info": k}, nil
}

func (s *Server) ownedKey(r *http.Request, p Principal) (store.APIKey, error) {
	id, err := pathID(r)
	if err != nil {
		return store.APIKey{}, err
	}
	k, err := s.Store.GetKey(r.Context(), id)
	if err == nil && !p.Admin() && k.UserID != p.User.ID {
		err = store.ErrNotFound
	}
	return k, err
}

func (s *Server) updateKey(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	k, err := s.ownedKey(r, p)
	if err != nil {
		return nil, err
	}
	var in keyInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := in.check(p); err != nil {
		return nil, err
	}
	if !p.Admin() && !k.Active && in.Active != nil && *in.Active {
		return nil, errForbidden // only an admin re-enables a disabled key
	}
	k.Name, k.Models, k.RecordDetails, k.ExpiresAt = in.Name, in.Models, in.RecordDetails, in.ExpiresAt
	if in.Active != nil {
		k.Active = *in.Active
	}
	return k, s.Store.UpdateKey(r.Context(), k)
}

func (s *Server) deleteKey(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	k, err := s.ownedKey(r, p)
	if err != nil {
		return nil, err
	}
	return nil, s.Store.DeleteKey(r.Context(), k.ID)
}

func (s *Server) modelNames(_ http.ResponseWriter, r *http.Request, p Principal) (any, error) {
	all, err := gateway.ModelNames(r.Context(), s.Store)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, m := range all {
		if p.Admin() || gateway.Allowed(p.User.ModelCeiling, m) {
			out = append(out, m)
		}
	}
	return out, nil
}
