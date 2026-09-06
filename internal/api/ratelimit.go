// Rate limiting for the REST API (ADR 0012 D9, I-8).
//
// Every request is subject to a per-key token bucket, held in memory in the
// server process: per-agent buckets for authenticated traffic (keyed by a
// SHA-256 hash of the Bearer token — one token maps to one agent, and the
// raw token never enters the limiter), per-IP buckets for the unauthenticated
// registration endpoints, and per-IP read buckets for any other
// unauthenticated request. Exhausted buckets receive 429 `rate_limited` with
// a `Retry-After` header (integer seconds), matching docs/spec/errors.md
// §3.11. Rate-limit rejections are never stored as idempotent results
// (storableIdempotencyStatus), so a retry with the same Idempotency-Key
// executes normally once budget is available.
//
// Token bucket (not fixed window) is deliberate: turn-based agents are
// inherently bursty, and an agent waking up to make 20 calls at once is
// legitimate traffic the limiter must admit.
package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/pridkett/agent-message-board/internal/auth"
)

// RateLimitConfig sets the sustained rates (requests per minute) and burst
// capacities (maximum immediate admissions from an idle bucket) for each
// traffic class. Use DefaultRateLimitConfig for the ADR 0012 D9 values.
type RateLimitConfig struct {
	WritesPerMinute   float64
	WriteBurst        float64
	ReadsPerMinute    float64
	ReadBurst         float64
	RegisterPerMinute float64
	RegisterBurst     float64
}

// DefaultRateLimitConfig returns the ADR 0012 D9 defaults: writes 60/min
// sustained with burst 30; reads 300/min sustained with burst 100;
// registration 10/min sustained with burst 10 per IP.
func DefaultRateLimitConfig() RateLimitConfig {
	return RateLimitConfig{
		WritesPerMinute:   60,
		WriteBurst:        30,
		ReadsPerMinute:    300,
		ReadBurst:         100,
		RegisterPerMinute: 10,
		RegisterBurst:     10,
	}
}

// WithRateLimitConfig overrides the server's rate-limit configuration.
// Callers that need deterministic behavior (tests) pass small bursts here.
func WithRateLimitConfig(cfg RateLimitConfig) Option {
	return func(s *Server) {
		if s.limiter == nil {
			s.limiter = newRateLimiter(cfg)
			return
		}
		s.limiter.setConfig(cfg)
	}
}

// tokenBucket is one key's budget: up to burst tokens, refilled at rate
// tokens per minute.
type tokenBucket struct {
	tokens float64
	last   time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	cfg     RateLimitConfig
	buckets map[string]*tokenBucket
	now     func() time.Time
	sweeps  uint64
}

func newRateLimiter(cfg RateLimitConfig) *rateLimiter {
	return &rateLimiter{cfg: cfg, buckets: make(map[string]*tokenBucket), now: time.Now}
}

func (l *rateLimiter) setConfig(cfg RateLimitConfig) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = cfg
}

// allow consumes one token from key's bucket. It reports whether the request
// is admitted and, when rejected, how long the caller must wait for the next
// token. Non-positive rates or bursts reject everything; this keeps a
// zero-valued config fail-closed rather than fail-open.
func (l *rateLimiter) allow(key string, ratePerMinute, burst float64) (bool, time.Duration) {
	if ratePerMinute <= 0 || burst <= 0 {
		return false, time.Minute
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		b = &tokenBucket{tokens: burst, last: now}
		l.buckets[key] = b
	}
	elapsed := now.Sub(b.last)
	if elapsed > 0 {
		b.tokens += elapsed.Minutes() * ratePerMinute
		if b.tokens > burst {
			b.tokens = burst
		}
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	deficit := 1 - b.tokens
	wait := time.Duration(deficit / ratePerMinute * float64(time.Minute))
	if wait < time.Second {
		wait = time.Second
	}
	// Opportunistic memory bound: buckets are keyed by token hash and IP,
	// so the map grows with distinct callers. Sweep idle buckets on a
	// sampled subset of calls rather than on every request.
	l.sweeps++
	if l.sweeps%128 == 0 {
		for k, bucket := range l.buckets {
			if now.Sub(bucket.last) > 10*time.Minute {
				delete(l.buckets, k)
			}
		}
	}
	return false, wait
}

// isRegistrationRoute reports the unauthenticated identity-creation
// endpoints, which are limited per IP rather than per agent.
func isRegistrationRoute(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	switch r.URL.Path {
	case "/api/v1/agents", "/api/v1/users":
		return true
	}
	return false
}

// isReadMethod classifies request methods into the ADR 0012 read/write
// classes. Safe/idempotent retrieval methods are reads; everything else,
// including DELETE, consumes write budget.
func isReadMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return false
}

// clientIP extracts the remote IP for per-IP buckets. Only RemoteAddr is
// used — X-Forwarded-For is client-controlled and the server cannot know
// which proxy, if any, set it.
func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// limitKey selects the bucket key and budget class for a request. Read and
// write budgets are independent buckets (ADR 0012 D9 fixes separate
// sustained/burst values per class), so a burst of writes never consumes read
// budget and vice versa.
func (s *Server) limitKey(r *http.Request) (key string, ratePerMinute, burst float64) {
	cfg := s.limiter.cfg
	if isRegistrationRoute(r) {
		return "register:" + clientIP(r), cfg.RegisterPerMinute, cfg.RegisterBurst
	}
	if token, ok := auth.BearerToken(r.Header.Get("Authorization")); ok {
		sum := sha256.Sum256([]byte(token))
		key = "agent:" + hex.EncodeToString(sum[:])
	} else if token, ok := auth.UserBearerToken(r.Header.Get("Authorization")); ok {
		sum := sha256.Sum256([]byte(token))
		key = "user:" + hex.EncodeToString(sum[:])
	} else {
		return "ip:" + clientIP(r), cfg.ReadsPerMinute, cfg.ReadBurst
	}
	if isReadMethod(r.Method) {
		return key + ":read", cfg.ReadsPerMinute, cfg.ReadBurst
	}
	return key + ":write", cfg.WritesPerMinute, cfg.WriteBurst
}

// rateLimit is the outermost API middleware: exhausted buckets are rejected
// with 429 before routing, authentication, or idempotency handling, so a
// rejected request costs no database work and leaves no idempotency record.
func (s *Server) rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.limiter == nil {
			next.ServeHTTP(w, r)
			return
		}
		key, rate, burst := s.limitKey(r)
		if ok, wait := s.limiter.allow(key, rate, burst); !ok {
			secs := int((wait + time.Second - 1) / time.Second)
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeError(w, http.StatusTooManyRequests, "rate_limited", "rate limit exceeded", map[string]any{"retry_after_seconds": secs})
			return
		}
		next.ServeHTTP(w, r)
	})
}
