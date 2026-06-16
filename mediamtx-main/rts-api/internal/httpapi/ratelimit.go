package httpapi

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// rateLimiter is a small in-memory sliding-window limiter keyed by client IP,
// used to throttle login attempts (brute-force protection).
type rateLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	max    int
	window time.Duration
}

func newRateLimiter(max int, window time.Duration) *rateLimiter {
	return &rateLimiter{hits: make(map[string][]time.Time), max: max, window: window}
}

// allow records an attempt for ip and reports whether it is within the limit.
func (rl *rateLimiter) allow(ip string) bool {
	if rl == nil || rl.max <= 0 {
		return true
	}
	now := time.Now()
	cutoff := now.Add(-rl.window)

	rl.mu.Lock()
	defer rl.mu.Unlock()

	kept := rl.hits[ip][:0]
	for _, t := range rl.hits[ip] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= rl.max {
		rl.hits[ip] = kept
		return false
	}
	rl.hits[ip] = append(kept, now)
	return true
}

// clientIP extracts the caller IP, honouring X-Forwarded-For's first hop when
// the API runs behind a trusted reverse proxy (e.g. the Caddy TLS front).
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.IndexByte(xff, ','); i >= 0 {
			xff = xff[:i]
		}
		return strings.TrimSpace(xff)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// rateLimited wraps a handler so each client IP is capped at cfg.LoginRateMax
// calls per window; over the limit returns 429 with Retry-After.
func (s *Server) rateLimited(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.loginLimiter.allow(clientIP(r)) {
			w.Header().Set("Retry-After", strconv.Itoa(int(s.cfg.LoginRateWindow.Seconds())))
			writeError(w, http.StatusTooManyRequests, "trop de tentatives, réessayez plus tard")
			return
		}
		next(w, r)
	}
}
