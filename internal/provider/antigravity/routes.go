package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

type wrap func(func(http.ResponseWriter, *http.Request) (any, error)) http.HandlerFunc

// Register mounts the OAuth and quota endpoints behind the admin guard.
func (s *Service) Register(mux *http.ServeMux, admin wrap) {
	mux.HandleFunc("GET /api/oauth/antigravity/start", admin(func(http.ResponseWriter, *http.Request) (any, error) {
		u, state, err := s.AuthURL()
		if errors.Is(err, errNoClient) {
			return nil, &UserError{err.Error()}
		}
		return map[string]string{"url": u, "state": state}, err
	}))
	mux.HandleFunc("POST /api/oauth/antigravity/exchange", admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var in struct {
			ProviderID  int64  `json:"provider_id"`
			Name        string `json:"name"`
			RedirectURL string `json:"redirect_url"`
		}
		if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&in) != nil {
			return nil, &UserError{"invalid JSON body"}
		}
		c, err := s.Exchange(r.Context(), in.ProviderID, in.Name, in.RedirectURL)
		var re *RequestError
		if errors.As(err, &re) {
			return nil, &UserError{re.Error()}
		}
		if err != nil {
			s.log.Warn("antigravity sign-in failed", "err", err)
			return nil, &UserError{err.Error()}
		}
		go func() { _ = s.PollQuota(context.WithoutCancel(r.Context()), c.ID) }()
		return c, nil
	}))
	mux.HandleFunc("GET /api/quota", admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.st.ListQuota(r.Context())
	}))
	mux.HandleFunc("POST /api/quota/refresh", admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := s.PollAll(r.Context()); err != nil {
			return nil, &UserError{err.Error()}
		}
		return nil, nil
	}))
}

// UserError is a message safe to show to an admin (HTTP 400).
type UserError struct{ Msg string }

func (e *UserError) Error() string       { return e.Msg }
func (e *UserError) UserMessage() string { return e.Msg }
