package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"example.com/sandbox/backend/internal/models"
)

// Server holds the handlers' dependencies. Cache is nil when REDIS_HOST is unset, and
// Sessions is nil unless AUTH_MODE=standin.
type Server struct {
	Store      Store
	Cache      CreativeCache
	Auth       *Authenticator
	Sessions   *StandinSessions
	CORSOrigin string
	Log        *slog.Logger
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("POST /v1/session", s.createSession)
	mux.HandleFunc("GET /v1/creatives", s.authed(s.listCreatives))
	mux.HandleFunc("POST /v1/creatives", s.authed(s.createCreative))
	mux.HandleFunc("GET /v1/creatives/{id}", s.authed(s.getCreative))
	return s.logRequests(s.cors(mux))
}

type principalKey struct{}

func principalFrom(ctx context.Context) Principal {
	p, _ := ctx.Value(principalKey{}).(Principal)
	return p
}

func (s *Server) authed(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := s.Auth.Authenticate(r)
		switch {
		case errors.Is(err, errForbidden):
			writeError(w, http.StatusForbidden, "forbidden")
			return
		case err != nil:
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
	}
}

// healthz answers with Cache-Control: no-store, so no proxy or browser serves a stored answer
// in place of asking the service.
func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, models.NewHealth("ok"))
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	if s.Sessions == nil {
		writeError(w, http.StatusNotFound, "the stand-in login is off")
		return
	}
	var req models.SessionRequest
	if !readJSON(w, r, &req) {
		return
	}
	token, exp, ok := s.Sessions.Login(req.Username, req.Password)
	if !ok {
		writeError(w, http.StatusUnauthorized, "wrong username or password")
		return
	}
	writeJSON(w, http.StatusOK, models.NewSession(token, exp))
}

func (s *Server) listCreatives(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListCreatives(r.Context(), principalFrom(r.Context()).OrgID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if list == nil {
		list = []models.Creative{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) createCreative(w http.ResponseWriter, r *http.Request) {
	var in models.CreativeInput
	if !readJSON(w, r, &in) {
		return
	}
	// Trim the name and collapse each run of whitespace inside it to one space, before the
	// 1-to-200 character limit counts it.
	name := strings.Join(strings.Fields(in.Name), " ")
	if n := utf8.RuneCountInString(name); n < 1 || n > 200 {
		writeError(w, http.StatusBadRequest, "name must be 1 to 200 characters")
		return
	}
	p := principalFrom(r.Context())
	c, err := s.Store.CreateCreative(r.Context(), p.OrgID, name, p.TestUser)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) getCreative(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !isUUID(id) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	ctx := r.Context()
	orgID := principalFrom(ctx).OrgID
	if s.Cache != nil {
		cached, hit, err := s.Cache.Get(ctx, id)
		if err != nil {
			s.Log.Warn("cache read failed", "err", err)
		}
		if hit && cached.OrgID == orgID {
			w.Header().Set("X-Cache", "hit")
			writeJSON(w, http.StatusOK, cached.Creative)
			return
		}
		w.Header().Set("X-Cache", "miss")
	}
	c, err := s.Store.GetCreative(ctx, orgID, id)
	if errors.Is(err, errNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if s.Cache != nil && Cacheable(c) {
		if err := s.Cache.Set(ctx, CachedCreative{OrgID: orgID, Creative: c}); err != nil {
			s.Log.Warn("cache write failed", "err", err)
		}
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) internal(w http.ResponseWriter, r *http.Request, err error) {
	s.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.CORSOrigin != "" && r.Header.Get("Origin") == s.CORSOrigin {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", s.CORSOrigin)
			h.Add("Vary", "Origin")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Expose-Headers", "X-Cache")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// logRequests logs one line per request: method, path, status and duration, never a header.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.Log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"ms", time.Since(start).Milliseconds())
	})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, models.NewErrorResponse(msg))
}
