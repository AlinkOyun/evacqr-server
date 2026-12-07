package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"qrevac/internal/auth"
	"qrevac/internal/config"
)

// fakeAuth подменяет хранилище сессий: репозиторий в этих тестах не вызывается.
type fakeAuth struct{ sessions map[string]*auth.Session }

func (f *fakeAuth) Authenticate(context.Context, string, string) (*auth.User, error) {
	return nil, auth.ErrInvalidCredentials
}
func (f *fakeAuth) CreateSession(context.Context, int64, string) (string, string, time.Time, error) {
	return "", "", time.Time{}, nil
}
func (f *fakeAuth) LookupSession(_ context.Context, token string) (*auth.Session, error) {
	if s, ok := f.sessions[token]; ok {
		return s, nil
	}
	return nil, auth.ErrNoSession
}
func (f *fakeAuth) DeleteSession(context.Context, string) error { return nil }

func newTestServer() http.Handler {
	fa := &fakeAuth{sessions: map[string]*auth.Session{
		"admin-token": {User: auth.User{ID: 1, Username: "adm", Roles: []string{"admin"}}, CSRFToken: "csrf-a"},
		"fire-token":  {User: auth.User{ID: 2, Username: "fire", Roles: []string{"firefighter"}}, CSRFToken: "csrf-f"},
	}}
	log := slog.New(slog.NewTextHandler(bytes.NewBuffer(nil), nil))
	return New(&config.Config{PublicBaseURL: "http://x", DataDir: "/tmp"}, nil, fa, log, Deps{}).Handler()
}

func do(h http.Handler, method, path, cookie, csrf, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

var adminRoutes = []struct{ method, path string }{
	{"GET", "/api/admin/stats"},
	{"POST", "/api/buildings"},
	{"PUT", "/api/buildings/1"},
	{"DELETE", "/api/buildings/1"},
	{"POST", "/api/buildings/1/floors"},
	{"PUT", "/api/floors/1"},
	{"DELETE", "/api/floors/1"},
	{"POST", "/api/floors/1/plan"},
	{"PUT", "/api/floors/1/plan"},
	{"DELETE", "/api/floors/1/plan"},
	{"GET", "/api/floors/1/qr-points"},
	{"POST", "/api/floors/1/qr-points"},
	{"PUT", "/api/qr-points/1"},
	{"DELETE", "/api/qr-points/1"},
	{"GET", "/api/qr-points/1/image"},
	{"GET", "/api/floors/1/objects"},
	{"POST", "/api/floors/1/objects"},
	{"PUT", "/api/objects/sensor/1"},
	{"DELETE", "/api/objects/edge/1"},
	{"POST", "/api/simulation/start"},
	{"POST", "/api/simulation/pause"},
	{"POST", "/api/simulation/resume"},
	{"POST", "/api/simulation/stop"},
	{"POST", "/api/simulation/reset"},
	{"GET", "/api/simulation/state"},
	{"GET", "/api/devices"},
	{"POST", "/api/devices"},
	{"POST", "/api/devices/1/revoke"},
}

func TestAdminRoutesRequireLogin(t *testing.T) {
	h := newTestServer()
	for _, rt := range adminRoutes {
		if rec := do(h, rt.method, rt.path, "", "", "{}"); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s без cookie: %d, ожидалось 401", rt.method, rt.path, rec.Code)
		}
		if rec := do(h, rt.method, rt.path, "bogus", "x", "{}"); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s с неверной сессией: %d, ожидалось 401", rt.method, rt.path, rec.Code)
		}
	}
}

func TestAdminRoutesForbidOtherRoles(t *testing.T) {
	h := newTestServer()
	for _, rt := range adminRoutes {
		if rec := do(h, rt.method, rt.path, "fire-token", "csrf-f", "{}"); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s для роли firefighter: %d, ожидалось 403", rt.method, rt.path, rec.Code)
		}
	}
}

func TestCSRFRequiredForMutations(t *testing.T) {
	h := newTestServer()
	for _, csrf := range []string{"", "wrong"} {
		rec := do(h, "POST", "/api/buildings", "admin-token", csrf, `{"name":"x"}`)
		if rec.Code != http.StatusForbidden {
			t.Errorf("CSRF %q: %d, ожидалось 403", csrf, rec.Code)
		}
	}
	// С верным токеном запрос доходит до валидации (пустое имя -> 400), репозиторий не нужен.
	rec := do(h, "POST", "/api/buildings", "admin-token", "csrf-a", `{"name":"  "}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("с верным CSRF и пустым именем: %d, ожидалось 400", rec.Code)
	}
}

func TestGuestCannotMutatePublicEndpoints(t *testing.T) {
	h := newTestServer()
	for _, rt := range []struct{ method, path string }{
		{"POST", "/api/qr/QR-AAAAAA"}, {"PUT", "/api/floors/1"}, {"DELETE", "/api/buildings/1"},
	} {
		if rec := do(h, rt.method, rt.path, "", "", ""); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s: %d", rt.method, rt.path, rec.Code)
		}
	}
}

func TestInvalidIDs(t *testing.T) {
	h := newTestServer()
	for _, p := range []string{"/api/floors/abc", "/api/floors/0", "/api/floors/-1/plan", "/api/buildings/x/floors"} {
		if rec := do(h, "GET", p, "", "", ""); rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s: %d, ожидалось 400", p, rec.Code)
		}
	}
}

func TestOriginCheck(t *testing.T) {
	h := newTestServer()
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewBufferString(`{}`))
	req.Host = "plans.example.com"
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("чужой Origin: %d, ожидалось 403", rec.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	h := newTestServer()
	body := `{"username":"victim","password":"nope"}`
	var last int
	for i := 0; i < 7; i++ {
		last = do(h, "POST", "/api/auth/login", "", "", body).Code
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("после серии неудач: %d, ожидалось 429", last)
	}
}

func TestMeReturnsCSRF(t *testing.T) {
	h := newTestServer()
	rec := do(h, "GET", "/api/auth/me", "admin-token", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("me: %d", rec.Code)
	}
	var out struct {
		CSRF string `json:"csrf_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.CSRF != "csrf-a" {
		t.Errorf("csrf_token = %q", out.CSRF)
	}
}

func TestValidPoint(t *testing.T) {
	cases := []struct {
		x, y, w, h float64
		ok         bool
	}{
		{0, 0, 100, 50, true}, {100, 50, 100, 50, true}, {50, 25, 100, 50, true},
		{-0.1, 10, 100, 50, false}, {10, -1, 100, 50, false}, {100.5, 10, 100, 50, false}, {10, 50.5, 100, 50, false},
	}
	for _, c := range cases {
		if got := validPoint(c.x, c.y, c.w, c.h); got != c.ok {
			t.Errorf("validPoint(%v,%v,%v,%v)=%v", c.x, c.y, c.w, c.h, got)
		}
	}
	nan := 0.0
	nan = nan / nan
	if validPoint(nan, 1, 10, 10) {
		t.Error("NaN должен отклоняться")
	}
}

func TestDeviceEndpointsRequireDeviceToken(t *testing.T) {
	h := newTestServer()
	for _, p := range []string{"/api/devices/sensor/readings", "/api/devices/sensor/status"} {
		// без токена
		if rec := do(h, "POST", p, "", "", `{"smoke":10}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s без токена: %d, ожидалось 401", p, rec.Code)
		}
		// сессия администратора не заменяет токен устройства
		if rec := do(h, "POST", p, "admin-token", "csrf-a", `{"smoke":10}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s с сессией администратора: %d, ожидалось 401", p, rec.Code)
		}
		// токен неправильного вида отклоняется до обращения к БД
		req := httptest.NewRequest("POST", p, bytes.NewBufferString(`{}`))
		req.Header.Set("Authorization", "Bearer not-a-device-token")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%s с чужим токеном: %d", p, rec.Code)
		}
	}
}

func TestRouteEndpointValidation(t *testing.T) {
	h := newTestServer()
	// публичный: без входа, но тело проверяется до обращения к сервисам
	if rec := do(h, "POST", "/api/routes/calculate", "", "", `{"qr_token":"  "}`); rec.Code != http.StatusBadRequest {
		t.Errorf("пустой токен: %d, ожидалось 400", rec.Code)
	}
	if rec := do(h, "POST", "/api/routes/calculate", "", "", `{"x":1}`); rec.Code != http.StatusBadRequest {
		t.Errorf("лишние поля: %d, ожидалось 400", rec.Code)
	}
}

func TestSimulationStartValidation(t *testing.T) {
	h := newTestServer()
	// все проверки диапазонов идут после обращения к БД за этажом, поэтому здесь проверяем только доступ и формат тела
	if rec := do(h, "POST", "/api/simulation/start", "admin-token", "csrf-a", `not json`); rec.Code != http.StatusBadRequest {
		t.Errorf("некорректный JSON: %d, ожидалось 400", rec.Code)
	}
}

func TestInRange(t *testing.T) {
	if !inRange(1, 0.2, 3) || inRange(3.1, 0.2, 3) || inRange(0.1, 0.2, 3) {
		t.Error("inRange")
	}
	nan := 0.0
	nan = nan / nan
	if inRange(nan, 0, 1) {
		t.Error("NaN вне диапазона")
	}
}
