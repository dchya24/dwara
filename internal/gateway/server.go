// Package gateway holds the data-plane HTTP surface.
package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/dchya24/ai-gateway/internal/crypt"
	"github.com/dchya24/ai-gateway/internal/router"
	"github.com/dchya24/ai-gateway/internal/store"
)

// Record describes one finished data-plane request for usage accounting.
type Record struct {
	Time                                 time.Time
	KeyID, UserID, ProviderID, ConnID    int64
	Model, Endpoint, ClientFormat, Error string
	Status                               int
	Latency, TTFB                        time.Duration
	In, Out, CacheRead, CacheWrite       int
	Reasoning                            int
	ReqBody, RespBody                    []byte // only when the key records details
}

// Options wires the data plane to the rest of the program.
type Options struct {
	Log     *slog.Logger
	Version string
	Store   store.Repository
	Router  *router.Router
	Box     *crypt.Box
	Client  *http.Client
	MaxBody int64
	// Per API key guards; 0 means unlimited.
	KeyMaxConcurrent, KeyRatePerMinute int
	// Secret returns the usable upstream credential of a connection,
	// refreshing it first when force is true or it is about to expire.
	Secret   func(ctx context.Context, p store.Provider, c store.Connection, force bool) (string, error)
	Record   func(Record) // nil = no accounting
	Backends map[string]Backend
}

type Server struct {
	Options
	guard guard
}

func New(o Options) *Server {
	if o.MaxBody == 0 {
		o.MaxBody = 32 << 20
	}
	s := &Server{Options: o, guard: guard{maxActive: o.KeyMaxConcurrent, perMinute: o.KeyRatePerMinute}}
	if s.Secret == nil {
		s.Secret = func(_ context.Context, _ store.Provider, c store.Connection, _ bool) (string, error) {
			if len(c.SecretEnc) == 0 {
				return "", nil
			}
			b, err := s.Box.Open(c.SecretEnc)
			return string(b), err
		}
	}
	return s
}

// Register adds the data-plane routes to mux.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("POST /v1/chat/completions", s.authed(fmtOpenAI, s.chat))
	mux.HandleFunc("POST /v1/messages", s.authed(fmtAnthropic, s.chat))
	mux.HandleFunc("POST /v1/messages/count_tokens", s.authed(fmtAnthropic, s.countTokens))
	for _, p := range []string{"/v1/responses", "/responses", "/codex/responses"} {
		mux.HandleFunc("POST "+p, s.authed(fmtResponses, s.chat))
	}
	mux.HandleFunc("GET /v1/models", s.authed(fmtOpenAI, s.models))
	mux.HandleFunc("POST /v1/embeddings", s.authed(fmtOpenAI, s.embeddings))
}

// Handler returns a data-plane-only handler (used by tests).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.Register(mux)
	return Recoverer(s.Log, mux)
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	status, code := "ok", http.StatusOK
	if err := s.Store.Ping(ctx); err != nil {
		status, code = "degraded", http.StatusServiceUnavailable
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"status": status, "version": s.Version})
}

// Recoverer turns handler panics into 500s.
func Recoverer(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				log.Error("panic in handler", "panic", v, "path", r.URL.Path)
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
