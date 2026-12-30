package app

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

const sessionCookie = "update_radar_session"

func (s *Server) securityHeaders(e *core.RequestEvent) error {
	header := e.Response.Header()
	header.Set("Content-Security-Policy", "default-src 'self'; base-uri 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data:; connect-src 'self'; manifest-src 'self'")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cross-Origin-Opener-Policy", "same-origin")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	if e.Request.TLS != nil || s.Config.TLSCert != "" || strings.HasPrefix(s.Config.ExternalURL, "https://") {
		header.Set("Strict-Transport-Security", "max-age=31536000")
	}
	if strings.HasPrefix(e.Request.URL.Path, "/api/") {
		header.Set("Cache-Control", "no-store")
	} else if strings.HasPrefix(e.Request.URL.Path, "/_nuxt/") {
		header.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		header.Set("Cache-Control", "no-cache")
	}
	return e.Next()
}

func (s *Server) sameOrigin(e *core.RequestEvent) error {
	origin := e.Request.Header.Get("Origin")
	if origin == "" {
		return e.Next()
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.User != nil {
		return e.ForbiddenError("Cross-origin requests are not allowed.", nil)
	}
	expected := s.configuredOrigin()
	if s.Config.ExternalURL == "" {
		scheme := "http"
		if e.Request.TLS != nil {
			scheme = "https"
		}
		expected = scheme + "://" + e.Request.Host
	}
	if strings.TrimRight(origin, "/") != strings.TrimRight(expected, "/") {
		return e.ForbiddenError("Cross-origin requests are not allowed.", nil)
	}
	return e.Next()
}

func (s *Server) cookieAuth(e *core.RequestEvent) error {
	if e.Auth != nil {
		return e.Next()
	}
	cookie, err := e.Request.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return e.Next()
	}
	record, err := s.App.FindAuthRecordByToken(cookie.Value, core.TokenTypeAuth)
	if err == nil && record != nil && record.Collection().Name == "users" {
		e.Auth = record
		e.Set("cookie_auth", true)
	}
	return e.Next()
}

func (s *Server) requireUser(next func(*core.RequestEvent) error) func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		if e.Auth == nil || e.Auth.Collection().Name != "users" {
			return e.UnauthorizedError("Sign in to continue.", nil)
		}
		if e.Get("cookie_auth") != nil && e.Request.Method != http.MethodGet && e.Request.Method != http.MethodHead {
			if e.Request.Header.Get("X-Update-Radar") != "1" {
				return e.ForbiddenError("A same-origin request header is required.", nil)
			}
		}
		return next(e)
	}
}

func (s *Server) requireSuperuser(next func(*core.RequestEvent) error) func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		if e.Auth == nil || !e.Auth.IsSuperuser() {
			return e.ForbiddenError("Administrator authorization is required.", nil)
		}
		return next(e)
	}
}

func (s *Server) parseTrustedProxies(values []string) error {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if strings.Contains(value, "/") {
			_, network, err := net.ParseCIDR(value)
			if err != nil {
				return err
			}
			s.proxies = append(s.proxies, *network)
			continue
		}
		ip := net.ParseIP(value)
		if ip == nil {
			return &net.ParseError{Type: "IP address", Text: value}
		}
		s.proxyIPs = append(s.proxyIPs, ip)
	}
	return nil
}

func (s *Server) trustedProxy(ip net.IP) bool {
	for _, candidate := range s.proxyIPs {
		if candidate.Equal(ip) {
			return true
		}
	}
	for index := range s.proxies {
		if s.proxies[index].Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Server) realIP(request *http.Request) string {
	remote := request.RemoteAddr
	if host, _, err := net.SplitHostPort(remote); err == nil {
		remote = host
	}
	remoteIP := net.ParseIP(remote)
	forwarded := request.Header.Get("X-Forwarded-For")
	if forwarded == "" || remoteIP == nil || !s.trustedProxy(remoteIP) {
		return remote
	}
	parts := strings.Split(forwarded, ",")
	for index := len(parts) - 1; index >= 0; index-- {
		candidate := strings.TrimSpace(parts[index])
		ip := net.ParseIP(candidate)
		if ip != nil && !s.trustedProxy(ip) {
			return candidate
		}
	}
	return strings.TrimSpace(parts[0])
}

type rateBucket struct {
	count   int
	resetAt time.Time
}

type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]rateBucket
	now     func() time.Time
}

func NewRateLimiter() *RateLimiter {
	return &RateLimiter{buckets: map[string]rateBucket{}, now: time.Now}
}

func (l *RateLimiter) Allow(key string, limit int, window time.Duration) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	bucket := l.buckets[key]
	if bucket.resetAt.IsZero() || !now.Before(bucket.resetAt) {
		bucket = rateBucket{resetAt: now.Add(window)}
	}
	if bucket.count >= limit {
		l.buckets[key] = bucket
		return false, time.Until(bucket.resetAt)
	}
	bucket.count++
	l.buckets[key] = bucket
	if len(l.buckets) > 10000 {
		for key, candidate := range l.buckets {
			if now.After(candidate.resetAt) {
				delete(l.buckets, key)
			}
		}
	}
	return true, 0
}

func (s *Server) rateLimit(e *core.RequestEvent) error {
	path := e.Request.URL.Path
	limit, window := 0, time.Minute
	key := s.realIP(e.Request)
	switch {
	case path == "/api/collections/users/auth-with-password":
		limit = 10
	case path == "/api/v1/auth/register":
		limit = 5
	case path == "/api/v1/auth/password":
		limit, key = 5, s.rateKey(e, key)
	case strings.HasPrefix(path, "/api/v1/imports/"):
		limit, key = 12, s.rateKey(e, key)
	case path == "/api/v1/checks":
		limit, key = 6, s.rateKey(e, key)
	case path == "/api/v1/products/discover":
		limit, key = 10, s.rateKey(e, key)
	case strings.HasSuffix(path, "/analysis") || (e.Request.Method == http.MethodPost && strings.HasSuffix(path, "/questions")):
		limit, key = 12, s.rateKey(e, key)
	case strings.HasSuffix(path, "/test"):
		limit, key = 6, s.rateKey(e, key)
	}
	if limit == 0 {
		return e.Next()
	}
	allowed, retryAfter := s.Limiter.Allow(path+":"+key, limit, window)
	if !allowed {
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		e.Response.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds()+0.5)))
		return e.TooManyRequestsError("Too many attempts. Wait before retrying.", nil)
	}
	return e.Next()
}

func (s *Server) rateKey(e *core.RequestEvent, fallback string) string {
	if e.Auth != nil {
		return e.Auth.Id
	}
	return fallback
}
