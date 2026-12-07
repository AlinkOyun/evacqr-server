package auth

import (
	"strings"
	"testing"
)

func TestHashAndVerify(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$") {
		t.Fatalf("неожиданный формат хеша: %s", h)
	}
	if strings.Contains(h, "correct horse") {
		t.Fatal("пароль не должен присутствовать в хеше")
	}
	ok, err := VerifyPassword("correct horse battery", h)
	if err != nil || !ok {
		t.Fatalf("верный пароль отклонён: ok=%v err=%v", ok, err)
	}
	ok, err = VerifyPassword("wrong password", h)
	if err != nil || ok {
		t.Fatalf("неверный пароль принят: ok=%v err=%v", ok, err)
	}
}

func TestHashIsSalted(t *testing.T) {
	a, _ := HashPassword("same-password")
	b, _ := HashPassword("same-password")
	if a == b {
		t.Fatal("одинаковые пароли должны давать разные хеши (соль)")
	}
}

func TestVerifyRejectsMalformed(t *testing.T) {
	for _, bad := range []string{"", "plain", "$argon2id$v=19$m=1,t=1,p=1$abc", "$bcrypt$v=19$m=1,t=1,p=1$YQ$YQ",
		"$argon2id$v=19$m=99999999,t=1,p=1$YQ$YQ"} {
		if ok, err := VerifyPassword("x", bad); ok || err == nil {
			t.Errorf("%q: ожидалась ошибка, получено ok=%v err=%v", bad, ok, err)
		}
	}
}
