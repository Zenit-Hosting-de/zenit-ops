package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

const tokenAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // unambiguous 8-char code

const (
	defaultAuthMaxFailures   = 5
	defaultAuthBaseBackoff   = 15 * time.Second
	defaultAuthMaxBackoff    = 5 * time.Minute
	defaultAuthEntryTTL      = 15 * time.Minute
	defaultAuthCleanupEvery  = 64
	defaultAuthMaxTrackedIPs = 4096
)

type authAttemptState struct {
	failures     int
	blockedUntil time.Time
	lastSeen     time.Time
}

// authRateLimiter enforces thread-safe per-IP failure tracking and exponential backoff
// with automatic stale-entry eviction to prevent unbounded memory growth.
type authRateLimiter struct {
	mu          sync.Mutex
	entries     map[string]*authAttemptState
	ops         int
	maxFailures int
	baseBackoff time.Duration
	maxBackoff  time.Duration
	entryTTL    time.Duration
	nowFn       func() time.Time
}

func newAuthRateLimiter() *authRateLimiter {
	return &authRateLimiter{
		entries:     make(map[string]*authAttemptState),
		maxFailures: defaultAuthMaxFailures,
		baseBackoff: defaultAuthBaseBackoff,
		maxBackoff:  defaultAuthMaxBackoff,
		entryTTL:    defaultAuthEntryTTL,
		nowFn:       time.Now,
	}
}

func (l *authRateLimiter) now() time.Time {
	if l != nil && l.nowFn != nil {
		return l.nowFn()
	}
	return time.Now()
}

func (l *authRateLimiter) check(ip string) (bool, time.Duration) {
	if l == nil || ip == "" {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.maybeCleanupLocked(now)

	st, ok := l.entries[ip]
	if !ok {
		return true, 0
	}
	if now.Before(st.blockedUntil) {
		return false, st.blockedUntil.Sub(now)
	}
	if now.Sub(st.lastSeen) > l.entryTTL {
		delete(l.entries, ip)
	}
	return true, 0
}

func (l *authRateLimiter) recordFailure(ip string) (bool, time.Duration) {
	if l == nil || ip == "" {
		return false, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.maybeCleanupLocked(now)

	st, ok := l.entries[ip]
	if !ok || now.Sub(st.lastSeen) > l.entryTTL {
		st = &authAttemptState{}
		l.entries[ip] = st
	}
	st.failures++
	st.lastSeen = now

	if st.failures >= l.maxFailures {
		shift := st.failures - l.maxFailures
		if shift > 5 {
			shift = 5
		}
		backoff := l.baseBackoff << shift
		if backoff > l.maxBackoff || backoff <= 0 {
			backoff = l.maxBackoff
		}
		st.blockedUntil = now.Add(backoff)
		return true, backoff
	}
	return false, 0
}

func (l *authRateLimiter) recordSuccess(ip string) {
	if l == nil || ip == "" {
		return
	}
	l.mu.Lock()
	delete(l.entries, ip)
	l.mu.Unlock()
}

func (l *authRateLimiter) maybeCleanupLocked(now time.Time) {
	l.ops++
	if l.ops < defaultAuthCleanupEvery && len(l.entries) <= defaultAuthMaxTrackedIPs {
		return
	}
	l.ops = 0
	for k, st := range l.entries {
		if !now.Before(st.blockedUntil) && now.Sub(st.lastSeen) > l.entryTTL {
			delete(l.entries, k)
		}
	}
	// Hard cap to prevent unbounded memory growth under IP-spray attacks.
	for len(l.entries) > defaultAuthMaxTrackedIPs {
		var oldestKey string
		var oldestTime time.Time
		first := true
		for k, st := range l.entries {
			if first || st.lastSeen.Before(oldestTime) {
				oldestKey = k
				oldestTime = st.lastSeen
				first = false
			}
		}
		if oldestKey == "" {
			break
		}
		delete(l.entries, oldestKey)
	}
}

const (
	streamTicketTTL        = 30 * time.Second
	maxActiveStreamTickets = 256
)

// Authenticator manages the 8-character access token and protects network API/stream routes.
// Direct loopback requests (127.0.0.1 / ::1 without proxy headers) are trusted locally without a token.
type Authenticator struct {
	token     string
	tokenPath string
	fromEnv   bool
	limiterMu sync.Mutex
	limiter   *authRateLimiter
	ticketsMu sync.Mutex
	tickets   map[string]time.Time
	ticketNow func() time.Time
}

// NewAuthenticator loads or generates the access token in dataDir/.access_token
// unless ZENIT_OPS_TOKEN is set in the environment.
func NewAuthenticator(dataDir string) (*Authenticator, error) {
	if envTok := strings.TrimSpace(os.Getenv("ZENIT_OPS_TOKEN")); envTok != "" {
		return &Authenticator{
			token:   envTok,
			fromEnv: true,
			limiter: newAuthRateLimiter(),
		}, nil
	}

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	tokenPath := filepath.Join(dataDir, ".access_token")
	raw, err := os.ReadFile(tokenPath)
	if err == nil {
		tok := strings.TrimSpace(string(raw))
		if tok != "" {
			return &Authenticator{
				token:     tok,
				tokenPath: tokenPath,
				limiter:   newAuthRateLimiter(),
			}, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	tok, err := generateToken(8)
	if err != nil {
		return nil, err
	}
	if err := fsutil.WriteFileAtomicWithDir(tokenPath, []byte(tok+"\n"), 0o700, 0o600); err != nil {
		return nil, err
	}
	return &Authenticator{
		token:     tok,
		tokenPath: tokenPath,
		limiter:   newAuthRateLimiter(),
	}, nil
}

// NewAuthenticatorWithToken creates an Authenticator with an explicit token (primarily for tests).
func NewAuthenticatorWithToken(tok string) *Authenticator {
	return &Authenticator{
		token:   tok,
		limiter: newAuthRateLimiter(),
	}
}

func (a *Authenticator) rateLimiter() *authRateLimiter {
	a.limiterMu.Lock()
	defer a.limiterMu.Unlock()
	if a.limiter == nil {
		a.limiter = newAuthRateLimiter()
	}
	return a.limiter
}

func (a *Authenticator) now() time.Time {
	if a != nil && a.ticketNow != nil {
		return a.ticketNow()
	}
	return time.Now()
}

// IssueStreamTicket creates a cryptographically random, short-lived, single-use ticket
// for authenticating WebSocket and SSE streams without placing the master token in URLs.
func (a *Authenticator) IssueStreamTicket() (string, error) {
	if a == nil {
		return "", errors.New("authenticator is nil")
	}
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	ticket := base64.RawURLEncoding.EncodeToString(buf[:])

	a.ticketsMu.Lock()
	defer a.ticketsMu.Unlock()
	if a.tickets == nil {
		a.tickets = make(map[string]time.Time)
	}
	now := a.now()
	for k, exp := range a.tickets {
		if !now.Before(exp) {
			delete(a.tickets, k)
		}
	}
	for len(a.tickets) >= maxActiveStreamTickets {
		var oldestKey string
		var oldestExp time.Time
		first := true
		for k, exp := range a.tickets {
			if first || exp.Before(oldestExp) {
				oldestKey = k
				oldestExp = exp
				first = false
			}
		}
		if oldestKey == "" {
			break
		}
		delete(a.tickets, oldestKey)
	}
	a.tickets[ticket] = now.Add(streamTicketTTL)
	return ticket, nil
}

// ConsumeStreamTicket atomically deletes and validates a single-use stream ticket.
func (a *Authenticator) ConsumeStreamTicket(ticket string) bool {
	if a == nil {
		return false
	}
	t := strings.TrimSpace(ticket)
	if t == "" {
		return false
	}
	a.ticketsMu.Lock()
	defer a.ticketsMu.Unlock()
	exp, ok := a.tickets[t]
	if !ok {
		return false
	}
	delete(a.tickets, t)
	return a.now().Before(exp)
}

func isStreamAuthRoute(path string) bool {
	return path == "/api/events/ws" ||
		path == "/api/events/stream" ||
		(strings.HasPrefix(path, "/api/ssh/") && strings.HasSuffix(path, "/ws"))
}

// Token returns the active access code.
func (a *Authenticator) Token() string {
	return a.token
}

// TokenPath returns the file path where the token is persisted (empty if set via env).
func (a *Authenticator) TokenPath() string {
	return a.tokenPath
}

// clientRateLimitKey extracts the client IP used as rate-limit key.
// Forwarding headers are honored only when the TCP peer is a trusted reverse proxy;
// X-Forwarded-For is parsed right-to-left (preferring the rightmost non-loopback hop)
// and X-Real-IP is only used as fallback when X-Forwarded-For contains no valid IP.
// Otherwise RemoteAddr is used strictly.
func clientRateLimitKey(r *http.Request) string {
	if r == nil {
		return ""
	}
	if isTrustedReverseProxy(r) {
		if xffIP := forwardedClientIP(r.Header.Values("X-Forwarded-For")); xffIP != "" {
			return xffIP
		}
		if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
			if ip := net.ParseIP(strings.Trim(realIP, "[]")); ip != nil {
				return ip.String()
			}
		}
	}
	host := strings.TrimSpace(r.RemoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	return host
}

// forwardedClientIP parses X-Forwarded-For values from right to left and returns
// the rightmost valid non-loopback IP, falling back to the rightmost valid loopback IP
// if every valid hop is loopback.
func forwardedClientIP(values []string) string {
	var fallbackLoopback string
	for i := len(values) - 1; i >= 0; i-- {
		parts := strings.Split(values[i], ",")
		for j := len(parts) - 1; j >= 0; j-- {
			candidate := strings.TrimSpace(parts[j])
			if candidate == "" {
				continue
			}
			ip := net.ParseIP(strings.Trim(candidate, "[]"))
			if ip == nil {
				continue
			}
			if !ip.IsLoopback() {
				return ip.String()
			}
			if fallbackLoopback == "" {
				fallbackLoopback = ip.String()
			}
		}
	}
	return fallbackLoopback
}

func hasHeaderValue(h http.Header, name string) bool {
	for _, v := range h.Values(name) {
		if strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

// CheckRateLimit checks whether the requesting IP is currently allowed to attempt authentication.
func (a *Authenticator) CheckRateLimit(r *http.Request) (bool, time.Duration) {
	if a == nil {
		return true, 0
	}
	return a.rateLimiter().check(clientRateLimitKey(r))
}

// RecordAuthFailure records a failed authentication attempt for the requesting IP and returns
// whether the IP is now rate-limited along with the retry-after duration.
func (a *Authenticator) RecordAuthFailure(r *http.Request) (bool, time.Duration) {
	if a == nil {
		return false, 0
	}
	return a.rateLimiter().recordFailure(clientRateLimitKey(r))
}

// RecordAuthSuccess resets any accumulated authentication failures for the requesting IP.
func (a *Authenticator) RecordAuthSuccess(r *http.Request) {
	if a == nil {
		return
	}
	a.rateLimiter().recordSuccess(clientRateLimitKey(r))
}

// WriteRateLimited writes a 429 Too Many Requests response with a Retry-After header.
func (a *Authenticator) WriteRateLimited(w http.ResponseWriter, retryAfter time.Duration) {
	secs := int(math.Ceil(retryAfter.Seconds()))
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusTooManyRequests)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":      "too many failed authentication attempts; please retry later",
		"retryAfter": secs,
	})
}

// IsLocalRequest returns true only when the TCP peer is a loopback address (127.0.0.1 / ::1)
// and no reverse-proxy forwarding headers are present.
func IsLocalRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if hasHeaderValue(r.Header, "X-Forwarded-For") ||
		hasHeaderValue(r.Header, "X-Forwarded-Host") ||
		hasHeaderValue(r.Header, "X-Forwarded-Proto") ||
		hasHeaderValue(r.Header, "X-Real-IP") ||
		hasHeaderValue(r.Header, "Forwarded") {
		return false
	}
	return isLoopbackRemoteAddr(r.RemoteAddr)
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host := strings.TrimSpace(remoteAddr)
	if host == "" {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isTrustedReverseProxy(r *http.Request) bool {
	if r == nil {
		return false
	}
	if isLoopbackRemoteAddr(r.RemoteAddr) {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZENIT_TRUST_PROXY"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func firstForwardedValue(raw string) string {
	val := strings.TrimSpace(raw)
	if val == "" {
		return ""
	}
	if idx := strings.IndexByte(val, ','); idx >= 0 {
		val = strings.TrimSpace(val[:idx])
	}
	return val
}

func forwardedProto(r *http.Request) string {
	if r == nil {
		return ""
	}
	proto := strings.ToLower(firstForwardedValue(r.Header.Get("X-Forwarded-Proto")))
	if proto == "http" || proto == "https" {
		return proto
	}
	return ""
}

func parseValidForwardedHost(raw string, isTLS bool) (host, port string, ok bool) {
	val := firstForwardedValue(raw)
	if val == "" || strings.ContainsAny(val, " \t\r\n/\\@?#") {
		return "", "", false
	}
	scheme := "http"
	if isTLS {
		scheme = "https"
	}
	u, err := url.Parse(scheme + "://" + val)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", "", false
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if h == "" {
		return "", "", false
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", "", false
		}
		return h, p, true
	}
	return h, effectivePort(scheme, ""), true
}

// Verify checks whether candidate matches the configured token using constant-time comparison.
func (a *Authenticator) Verify(candidate string) bool {
	c := strings.TrimSpace(candidate)
	if c == "" || a.token == "" {
		return false
	}
	candSum := sha256.Sum256([]byte(c))
	tokSum := sha256.Sum256([]byte(a.token))
	return subtle.ConstantTimeCompare(candSum[:], tokSum[:]) == 1
}

// ExtractToken extracts the token from Authorization Bearer header, X-Zenit-Token header, or ?token= query param.
func ExtractToken(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); auth != "" {
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			return strings.TrimSpace(auth[7:])
		}
	}
	if hdr := r.Header.Get("X-Zenit-Token"); hdr != "" {
		return strings.TrimSpace(hdr)
	}
	if q := r.URL.Query().Get("token"); q != "" {
		return strings.TrimSpace(q)
	}
	return ""
}

// Middleware protects network API and WebSocket/SSE routes with token authentication,
// while allowing direct local loopback access without requiring an access code.
func (a *Authenticator) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if IsLocalRequest(r) {
			next.ServeHTTP(w, r)
			return
		}
		if allowed, retryAfter := a.CheckRateLimit(r); !allowed {
			a.WriteRateLimited(w, retryAfter)
			return
		}
		if isStreamAuthRoute(r.URL.Path) {
			if t := strings.TrimSpace(r.URL.Query().Get("ticket")); t != "" {
				if a.ConsumeStreamTicket(t) {
					next.ServeHTTP(w, r)
					return
				}
				if blocked, retryAfter := a.RecordAuthFailure(r); blocked {
					a.WriteRateLimited(w, retryAfter)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": "unauthorized: invalid or expired stream ticket",
				})
				return
			}
		}
		tok := ExtractToken(r)
		if !a.Verify(tok) {
			if blocked, retryAfter := a.RecordAuthFailure(r); blocked {
				a.WriteRateLimited(w, retryAfter)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "unauthorized: valid access token required for network access",
			})
			return
		}
		a.RecordAuthSuccess(r)
		next.ServeHTTP(w, r)
	})
}

func generateToken(length int) (string, error) {
	var sb strings.Builder
	max := big.NewInt(int64(len(tokenAlphabet)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		sb.WriteByte(tokenAlphabet[n.Int64()])
	}
	return sb.String(), nil
}

// isMutatingMethod returns true for HTTP methods that modify state and require CSRF protection.
func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

// isAllowedOrigin validates an HTTP Origin header against a strict allowlist derived from r.Host
// and local loopback/LAN interface addresses on the active port.
func isAllowedOrigin(r *http.Request, origin string) bool {
	return isAllowedOriginWithConfig(r, origin, 0, "", "")
}

func isAllowedOriginWithConfig(r *http.Request, origin string, configuredPort int, localURL, lanURL string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return false
	}
	if u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	originHost := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if originHost == "" {
		return false
	}
	originPort := effectivePort(scheme, u.Port())

	trustedProxy := isTrustedReverseProxy(r)
	fwdProto := ""
	if trustedProxy {
		fwdProto = forwardedProto(r)
	}
	reqIsTLS := r != nil && (r.TLS != nil || fwdProto == "https")
	schemeMatchesForwarded := fwdProto == "" || scheme == fwdProto

	// 1. Exact host:port match with r.Host (same-origin), honoring X-Forwarded-Proto
	//    (and X-Forwarded-Host when valid) for trusted TLS-terminating reverse proxies.
	var reqHost, reqPort string
	var hasExplicitReqPort bool
	if r != nil && strings.TrimSpace(r.Host) != "" {
		reqHost, reqPort, hasExplicitReqPort = parseHostPort(r.Host, reqIsTLS)
		if reqHost != "" && originHost == reqHost && originPort == reqPort && schemeMatchesForwarded {
			return true
		}
	}
	if trustedProxy && r != nil {
		if fwdHost, fwdPort, ok := parseValidForwardedHost(r.Header.Get("X-Forwarded-Host"), reqIsTLS); ok {
			if originHost == fwdHost && originPort == fwdPort && schemeMatchesForwarded {
				return true
			}
		}
	}

	// 2. Exact match against configured LocalURL / LANURL.
	for _, rawCfg := range []string{localURL, lanURL} {
		if cfgURL, err := url.Parse(strings.TrimSpace(rawCfg)); err == nil && cfgURL.Host != "" {
			cfgScheme := strings.ToLower(strings.TrimSpace(cfgURL.Scheme))
			cfgHost := strings.ToLower(strings.TrimSpace(cfgURL.Hostname()))
			cfgPort := effectivePort(cfgScheme, cfgURL.Port())
			if cfgHost != "" && originHost == cfgHost && originPort == cfgPort {
				return true
			}
		}
	}

	// 3. Loopback or local LAN host on the server's active port (never arbitrary ports).
	portMatches := false
	if hasExplicitReqPort && originPort == reqPort {
		portMatches = true
	} else if !hasExplicitReqPort && reqPort != "" && originPort == reqPort && (isLoopbackHost(reqHost) || isAllowedLANHost(reqHost, lanURL)) {
		portMatches = true
	}
	if !portMatches && configuredPort > 0 && originPort == strconv.Itoa(configuredPort) {
		portMatches = true
	}
	if !portMatches {
		return false
	}

	if isLoopbackHost(originHost) {
		return true
	}
	if isAllowedLANHost(originHost, lanURL) {
		return true
	}
	return false
}

func checkWebSocketOrigin(r *http.Request) bool {
	return checkWebSocketOriginWithConfig(r, 0, "", "")
}

func checkWebSocketOriginWithConfig(r *http.Request, configuredPort int, localURL, lanURL string) bool {
	if r == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		// Non-browser WebSocket clients do not send an Origin header.
		return true
	}
	return isAllowedOriginWithConfig(r, origin, configuredPort, localURL, lanURL)
}

func effectivePort(scheme, explicitPort string) string {
	if explicitPort != "" {
		return explicitPort
	}
	if strings.EqualFold(scheme, "https") {
		return "443"
	}
	return "80"
}

func parseHostPort(hostHeader string, isTLS bool) (host, port string, explicitPort bool) {
	trimmed := strings.TrimSpace(hostHeader)
	if trimmed == "" {
		return "", "", false
	}
	if h, p, err := net.SplitHostPort(trimmed); err == nil {
		return strings.ToLower(strings.Trim(h, "[]")), p, true
	}
	host = strings.ToLower(strings.Trim(trimmed, "[]"))
	if isTLS {
		return host, "443", false
	}
	return host, "80", false
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func isAllowedLANHost(host, lanURL string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "" {
		return false
	}
	if lanURL != "" {
		if u, err := url.Parse(strings.TrimSpace(lanURL)); err == nil {
			if strings.EqualFold(strings.TrimSpace(u.Hostname()), h) {
				return true
			}
		}
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range ifaces {
		if (iface.Flags & net.FlagUp) == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP != nil && ipNet.IP.Equal(ip) {
				return true
			}
		}
	}
	return false
}
