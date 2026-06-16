// Package token issues and verifies compact HMAC-SHA256 session tokens
// (header-less JWT-like: base64url(payload).base64url(signature)). No external
// dependency is required.
package token

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type claims struct {
	Sub  string `json:"sub"`
	Role string `json:"role"`
	Exp  int64  `json:"exp"`
}

func Sign(secret []byte, sub, role string, ttl time.Duration) string {
	payload, _ := json.Marshal(claims{Sub: sub, Role: role, Exp: time.Now().Add(ttl).Unix()})
	p := b64(payload)
	return p + "." + b64(sign(secret, p))
}

// Verify checks the signature and expiry, returning the subject and role.
func Verify(secret []byte, tok string) (sub string, role string, err error) {
	p, sig, ok := strings.Cut(tok, ".")
	if !ok || p == "" || sig == "" {
		return "", "", errors.New("jeton mal formé")
	}
	if !hmac.Equal([]byte(sig), []byte(b64(sign(secret, p)))) {
		return "", "", errors.New("signature invalide")
	}
	raw, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return "", "", errors.New("payload illisible")
	}
	var c claims
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", "", errors.New("payload invalide")
	}
	if time.Now().Unix() > c.Exp {
		return "", "", errors.New("jeton expiré")
	}
	return c.Sub, c.Role, nil
}

func sign(secret []byte, msg string) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
