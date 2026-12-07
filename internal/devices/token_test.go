package devices

import (
	"strings"
	"testing"
)

func TestTokenRoundTrip(t *testing.T) {
	tok, hash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tok, "qd_") || len(tok) < 40 {
		t.Errorf("токен: %q", tok)
	}
	if Hash(tok) != hash || strings.Contains(hash, tok) {
		t.Error("хеш должен совпадать и не содержать токен")
	}
	tok2, hash2, _ := NewToken()
	if tok == tok2 || hash == hash2 {
		t.Error("токены должны быть уникальными")
	}
}

func TestFromHeader(t *testing.T) {
	tok, _, _ := NewToken()
	if got, ok := FromHeader("Bearer " + tok); !ok || got != tok {
		t.Error("корректный заголовок не разобран")
	}
	if _, ok := FromHeader("bearer " + tok); !ok {
		t.Error("схема без учёта регистра")
	}
	for _, bad := range []string{"", "Bearer", "Bearer ", "Basic " + tok, "Bearer abc", "Bearer qd_" + strings.Repeat("x", 200)} {
		if _, ok := FromHeader(bad); ok {
			t.Errorf("%q должен отклоняться", bad)
		}
	}
}
