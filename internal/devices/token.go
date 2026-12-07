// Package devices: токены устройств. В БД хранится только SHA-256, сам токен виден один раз при выдаче.
package devices

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

const prefix = "qd_"

// NewToken возвращает случайный токен (256 бит) и его хеш для хранения.
func NewToken() (token, hash string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", "", err
	}
	token = prefix + base64.RawURLEncoding.EncodeToString(b)
	return token, Hash(token), nil
}

func Hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// FromHeader извлекает токен из заголовка «Authorization: Bearer <токен>».
func FromHeader(h string) (string, bool) {
	const p = "Bearer "
	if len(h) <= len(p) || !strings.EqualFold(h[:len(p)], p) {
		return "", false
	}
	t := strings.TrimSpace(h[len(p):])
	if !strings.HasPrefix(t, prefix) || len(t) > 128 {
		return "", false
	}
	return t, true
}
