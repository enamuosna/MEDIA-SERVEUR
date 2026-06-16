// Package httpapi exposes the REST endpoints: reporter login, the MediaMTX
// authentication webhook, and the admin IAM (user CRUD).
package httpapi

import (
	"context"
	_ "embed"
	"log"
	"net/http"
	"strings"
	"time"

	"rts-api/internal/config"
	"rts-api/internal/mediamtx"
	"rts-api/internal/store"
	"rts-api/internal/token"
)

//go:embed dashboard.html
var dashboardHTML []byte

type Server struct {
	cfg          config.Config
	store        *store.Store
	mtx          *mediamtx.Client
	output       *outputState
	loginLimiter *rateLimiter
}

func New(cfg config.Config, st *store.Store) *Server {
	return &Server{
		cfg:          cfg,
		store:        st,
		mtx:          mediamtx.New(cfg.MediaMTXAPIURL, cfg.MediaMTXPlaybackURL),
		output:       newOutputState(st),
		loginLimiter: newRateLimiter(cfg.LoginRateMax, cfg.LoginRateWindow),
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.health)

	// Supervisor dashboard (web page, public; the page logs in via /auth/login).
	mux.HandleFunc("GET /{$}", s.dashboard)
	mux.HandleFunc("GET /dashboard", s.dashboard)

	// Reporter authentication (rate-limited against brute force) + MediaMTX webhook.
	mux.HandleFunc("POST /auth/login", s.rateLimited(s.login))
	mux.HandleFunc("POST /v1/mediamtx/auth", s.mediamtxAuth)

	// IAM (admin only).
	mux.HandleFunc("GET /v1/users", s.requireAdmin(s.listUsers))
	mux.HandleFunc("POST /v1/users", s.requireAdmin(s.createUser))
	mux.HandleFunc("GET /v1/users/{id}", s.requireAdmin(s.getUser))
	mux.HandleFunc("PATCH /v1/users/{id}", s.requireAdmin(s.updateUser))
	mux.HandleFunc("DELETE /v1/users/{id}", s.requireAdmin(s.deleteUser))

	// Supervisor: live streams + force-disconnect + DVR recordings (admin only).
	mux.HandleFunc("GET /v1/streams", s.requireAdmin(s.listStreams))
	mux.HandleFunc("POST /v1/streams/{name}/kick", s.requireAdmin(s.kickStream))
	mux.HandleFunc("GET /v1/recordings", s.requireAdmin(s.listRecordings))
	// On-demand recording control (régie REC button) — recording is NOT automatic.
	mux.HandleFunc("GET /v1/recording", s.requireAdmin(s.listRecording))
	mux.HandleFunc("POST /v1/recording/{name}", s.requireAdmin(s.startRecording))
	mux.HandleFunc("DELETE /v1/recording/{name}", s.requireAdmin(s.stopRecording))
	// Recording files: serve (range-enabled, plays in browser) + manage (delete).
	// Download auth is accepted via header OR ?token= so it works as a plain <a> link.
	mux.HandleFunc("GET /v1/recordings/download", s.downloadRecording)
	mux.HandleFunc("DELETE /v1/recordings/{path}/{file}", s.requireAdmin(s.deleteRecordingFile))
	mux.HandleFunc("DELETE /v1/recordings/{path}", s.requireAdmin(s.deleteRecordingPath))
	// Real-time disk usage of the recordings volume.
	mux.HandleFunc("GET /v1/storage", s.requireAdmin(s.getStorage))

	// Supervision (NOC health board) + Prometheus metrics exposition.
	mux.HandleFunc("GET /v1/supervision", s.requireAdmin(s.getSupervision))
	mux.HandleFunc("GET /metrics", s.prometheusMetrics)

	// SDI program output (régie TV via a host-side Blackmagic DeckLink card).
	mux.HandleFunc("GET /v1/output", s.requireAdmin(s.getOutput))
	mux.HandleFunc("POST /v1/output", s.requireAdmin(s.setOutput))
	mux.HandleFunc("DELETE /v1/output", s.requireAdmin(s.clearOutput))
	mux.HandleFunc("POST /v1/output/heartbeat", s.outputHeartbeat) // host playout agent

	return logRequests(mux)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) dashboard(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(dashboardHTML)
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		const prefix = "Bearer "
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, prefix) {
			writeError(w, http.StatusUnauthorized, "jeton d'administration manquant")
			return
		}
		sub, role, err := token.Verify([]byte(s.cfg.JWTSecret), strings.TrimPrefix(auth, prefix))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "jeton invalide: "+err.Error())
			return
		}
		if role != "admin" {
			writeError(w, http.StatusForbidden, "réservé aux administrateurs")
			return
		}
		// Revocation: re-check the account still exists, is active and still admin,
		// so deactivating/deleting/demoting a user invalidates their token at once.
		if !s.accountStillValid(r.Context(), sub, "admin") {
			writeError(w, http.StatusUnauthorized, "jeton révoqué (compte désactivé ou supprimé)")
			return
		}
		next(w, r)
	}
}

// accountStillValid reports whether the token subject is a live account that is
// active and still holds the expected role. Backs stateless-token revocation.
func (s *Server) accountStillValid(ctx context.Context, userID, wantRole string) bool {
	u, err := s.store.GetByID(ctx, userID)
	return err == nil && u.Active && u.Role == wantRole
}

// isAdmin validates an admin token taken from the Authorization header or, as a
// fallback for download links, the "token" query parameter.
func (s *Server) isAdmin(r *http.Request) bool {
	tok := ""
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
		tok = strings.TrimPrefix(a, "Bearer ")
	} else if q := r.URL.Query().Get("token"); q != "" {
		tok = q
	}
	if tok == "" {
		return false
	}
	sub, role, err := token.Verify([]byte(s.cfg.JWTSecret), tok)
	if err != nil || role != "admin" {
		return false
	}
	return s.accountStillValid(r.Context(), sub, "admin")
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}
