package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const tokenAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // unambiguous 8-char code

// Authenticator manages the 8-character access token and protects API/stream routes.
type Authenticator struct {
	token     string
	tokenPath string
	fromEnv   bool
}

// NewAuthenticator loads or generates the access token in dataDir/.access_token
// unless ZENIT_OPS_TOKEN is set in the environment.
func NewAuthenticator(dataDir string) (*Authenticator, error) {
	if envTok := strings.TrimSpace(os.Getenv("ZENIT_OPS_TOKEN")); envTok != "" {
		return &Authenticator{
			token:   envTok,
			fromEnv: true,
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
			}, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	tok, err := generateToken(8)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(tokenPath, []byte(tok+"\n"), 0o600); err != nil {
		return nil, err
	}
	return &Authenticator{
		token:     tok,
		tokenPath: tokenPath,
	}, nil
}

// NewAuthenticatorWithToken creates an Authenticator with an explicit token (primarily for tests).
func NewAuthenticatorWithToken(tok string) *Authenticator {
	return &Authenticator{token: tok}
}

// Token returns the active access code.
func (a *Authenticator) Token() string {
	return a.token
}

// TokenPath returns the file path where the token is persisted (empty if set via env).
func (a *Authenticator) TokenPath() string {
	return a.tokenPath
}

// Verify checks whether candidate matches the configured token using constant-time comparison.
func (a *Authenticator) Verify(candidate string) bool {
	c := strings.TrimSpace(candidate)
	if c == "" || a.token == "" {
		return false
	}
	if len(c) != len(a.token) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c), []byte(a.token)) == 1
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

// Middleware protects API and WebSocket/SSE routes with token authentication.
func (a *Authenticator) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		tok := ExtractToken(r)
		if !a.Verify(tok) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "unauthorized: valid access token required",
			})
			return
		}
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
