// Package api содержит HTTP-обработчики, middleware и маршрутизацию.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"qrevac/internal/auth"
	"qrevac/internal/config"
	"qrevac/internal/repositories"
	"qrevac/internal/sensors"
	"qrevac/internal/services"
	"qrevac/internal/simulation"
)

const cookieName = "qrevac_session"

const (
	roleAdmin = "admin"
	roleAny   = ""
)

// Authenticator — то, что API требует от слоя аутентификации (auth.Store).
type Authenticator interface {
	Authenticate(ctx context.Context, username, password string) (*auth.User, error)
	CreateSession(ctx context.Context, userID int64, userAgent string) (token, csrf string, expires time.Time, err error)
	LookupSession(ctx context.Context, token string) (*auth.Session, error)
	DeleteSession(ctx context.Context, token string) error
}

// Deps — сервисы этапа 3: приём показаний, маршруты, симуляция.
type Deps struct {
	Sensors *sensors.Service
	Routes  *services.RouteService
	Sim     *simulation.Manager
}

type Server struct {
	cfg      *config.Config
	repo     *repositories.Repo
	auth     Authenticator
	log      *slog.Logger
	sensors  *sensors.Service
	routes   *services.RouteService
	sim      *simulation.Manager
	userLim  *limiter
	ipLim    *limiter
	routeLim *limiter
	devLim   *limiter
}

func New(cfg *config.Config, repo *repositories.Repo, a Authenticator, log *slog.Logger, deps Deps) *Server {
	return &Server{
		cfg: cfg, repo: repo, auth: a, log: log,
		sensors: deps.Sensors, routes: deps.Routes, sim: deps.Sim,
		userLim:  newLimiter(5, 15*time.Minute),
		ipLim:    newLimiter(30, 15*time.Minute),
		routeLim: newLimiter(600, time.Minute), // много посетителей могут сидеть за одним NAT торгового центра
		devLim:   newLimiter(600, time.Minute),
	}
}

// Handler собирает маршруты. Права проверяются в каждом обработчике через s.require.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Авторизация
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.require(roleAny, s.logout))
	mux.HandleFunc("GET /api/auth/me", s.require(roleAny, s.me))

	// Публичные (гость, только чтение)
	mux.HandleFunc("GET /api/buildings", s.listBuildings)
	mux.HandleFunc("GET /api/buildings/{id}/floors", s.listFloors)
	mux.HandleFunc("GET /api/floors/{id}", s.getFloor)
	mux.HandleFunc("GET /api/floors/{id}/plan", s.getPlan)
	mux.HandleFunc("GET /api/qr/{token}", s.resolveQR)

	// Маршруты: гость получает демонстрационный маршрут от своей QR-точки
	mux.HandleFunc("POST /api/routes/calculate", s.calcRoute)

	// Устройства: собственная аутентификация по токену, без пользовательских сессий
	mux.HandleFunc("POST /api/devices/sensor/readings", s.requireDevice("readings", s.deviceReadings))
	mux.HandleFunc("POST /api/devices/sensor/status", s.requireDevice("status", s.deviceStatus))

	// Администратор
	mux.HandleFunc("GET /api/admin/stats", s.require(roleAdmin, s.stats))
	mux.HandleFunc("POST /api/buildings", s.require(roleAdmin, s.createBuilding))
	mux.HandleFunc("PUT /api/buildings/{id}", s.require(roleAdmin, s.updateBuilding))
	mux.HandleFunc("DELETE /api/buildings/{id}", s.require(roleAdmin, s.deleteBuilding))
	mux.HandleFunc("POST /api/buildings/{id}/floors", s.require(roleAdmin, s.createFloor))
	mux.HandleFunc("PUT /api/floors/{id}", s.require(roleAdmin, s.updateFloor))
	mux.HandleFunc("DELETE /api/floors/{id}", s.require(roleAdmin, s.deleteFloor))
	mux.HandleFunc("POST /api/floors/{id}/plan", s.require(roleAdmin, s.uploadPlan(false)))
	mux.HandleFunc("PUT /api/floors/{id}/plan", s.require(roleAdmin, s.uploadPlan(true)))
	mux.HandleFunc("DELETE /api/floors/{id}/plan", s.require(roleAdmin, s.deletePlan))
	mux.HandleFunc("GET /api/floors/{id}/qr-points", s.require(roleAdmin, s.listQRPoints))
	mux.HandleFunc("POST /api/floors/{id}/qr-points", s.require(roleAdmin, s.createQRPoint))
	mux.HandleFunc("PUT /api/qr-points/{id}", s.require(roleAdmin, s.updateQRPoint))
	mux.HandleFunc("DELETE /api/qr-points/{id}", s.require(roleAdmin, s.deleteQRPoint))
	mux.HandleFunc("GET /api/qr-points/{id}/image", s.require(roleAdmin, s.qrImage))

	// Пространственные объекты (этап 2): датчики, камеры, узлы и рёбра графа, опасные зоны.
	mux.HandleFunc("GET /api/floors/{id}/objects", s.require(roleAdmin, s.listObjects))
	mux.HandleFunc("POST /api/floors/{id}/objects", s.require(roleAdmin, s.createObject))
	mux.HandleFunc("PUT /api/objects/{kind}/{id}", s.require(roleAdmin, s.updateObject))
	mux.HandleFunc("DELETE /api/objects/{kind}/{id}", s.require(roleAdmin, s.deleteObject))

	// Симуляция и устройства (администратор)
	mux.HandleFunc("POST /api/simulation/start", s.require(roleAdmin, s.simStart))
	mux.HandleFunc("POST /api/simulation/pause", s.require(roleAdmin, s.simControl(func(m *simulation.Manager, r *http.Request) error { return m.Pause(r.Context()) })))
	mux.HandleFunc("POST /api/simulation/resume", s.require(roleAdmin, s.simControl(func(m *simulation.Manager, r *http.Request) error { return m.Resume(r.Context()) })))
	mux.HandleFunc("POST /api/simulation/stop", s.require(roleAdmin, s.simControl(func(m *simulation.Manager, r *http.Request) error { return m.Stop(r.Context()) })))
	mux.HandleFunc("POST /api/simulation/reset", s.require(roleAdmin, s.simControl(func(m *simulation.Manager, r *http.Request) error { return m.Reset(r.Context()) })))
	mux.HandleFunc("GET /api/simulation/state", s.require(roleAdmin, s.simState))
	mux.HandleFunc("GET /api/devices", s.require(roleAdmin, s.listDevices))
	mux.HandleFunc("POST /api/devices", s.require(roleAdmin, s.issueDevice))
	mux.HandleFunc("POST /api/devices/{id}/revoke", s.require(roleAdmin, s.revokeDevice))

	return s.recoverer(s.logging(s.securityHeaders(s.originCheck(mux))))
}

// ---------- сессии и права ----------

type ctxKey struct{}

func sessionFrom(r *http.Request) *auth.Session {
	sess, _ := r.Context().Value(ctxKey{}).(*auth.Session)
	return sess
}

// require проверяет сессию, роль и (для изменяющих методов) CSRF-токен.
func (s *Server) require(role string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil || c.Value == "" {
			writeErr(w, http.StatusUnauthorized, "Требуется вход в систему")
			return
		}
		sess, err := s.auth.LookupSession(r.Context(), c.Value)
		if errors.Is(err, auth.ErrNoSession) {
			writeErr(w, http.StatusUnauthorized, "Сессия истекла, войдите снова")
			return
		}
		if err != nil {
			s.log.Error("проверка сессии", "err", err)
			writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
			return
		}
		if role != roleAny && !sess.User.HasRole(role) {
			writeErr(w, http.StatusForbidden, "Недостаточно прав")
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(sess.CSRFToken)) != 1 {
				writeErr(w, http.StatusForbidden, "Неверный CSRF-токен")
				return
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, sess)))
	}
}

// ---------- middleware ----------

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.Info("запрос", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"ms", time.Since(start).Milliseconds(), "ip", clientIP(r))
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("паника в обработчике", "panic", rec, "path", r.URL.Path)
				writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// originCheck отклоняет изменяющие запросы с чужим заголовком Origin.
func (s *Server) originCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || u.Host != r.Host {
					writeErr(w, http.StatusForbidden, "Недопустимый источник запроса")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ---------- ограничение попыток входа ----------

type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	m      map[string]*attempts
}

type attempts struct {
	n     int
	first time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, m: map[string]*attempts{}}
}

func (l *limiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.m[key]
	if a == nil {
		return false
	}
	if time.Since(a.first) > l.window {
		delete(l.m, key)
		return false
	}
	return a.n >= l.max
}

func (l *limiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.m) > 10000 {
		for k, a := range l.m {
			if time.Since(a.first) > l.window {
				delete(l.m, k)
			}
		}
	}
	a := l.m[key]
	if a == nil || time.Since(a.first) > l.window {
		l.m[key] = &attempts{n: 1, first: time.Now()}
		return
	}
	a.n++
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	delete(l.m, key)
	l.mu.Unlock()
}

// ---------- вспомогательные функции ----------

// clientIP берёт адрес из X-Real-IP (его выставляет nginx; backend наружу не опубликован).
func clientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeErr(w, http.StatusBadRequest, "Некорректное тело запроса (ожидается JSON)")
		return false
	}
	return true
}

func parseID(v string) (int64, bool) {
	id, err := strconv.ParseInt(v, 10, 64)
	return id, err == nil && id > 0
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := parseID(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "Некорректный идентификатор")
		return 0, false
	}
	return id, true
}

// repoErr переводит ошибки репозитория в HTTP-ответы.
func (s *Server) repoErr(w http.ResponseWriter, r *http.Request, err error, dupMsg, refMsg string) {
	switch {
	case errors.Is(err, repositories.ErrNotFound):
		writeErr(w, http.StatusNotFound, "Не найдено")
	case errors.Is(err, repositories.ErrDuplicate):
		writeErr(w, http.StatusConflict, dupMsg)
	case errors.Is(err, repositories.ErrReferenced):
		writeErr(w, http.StatusConflict, refMsg)
	default:
		s.log.Error("ошибка БД", "err", err, "path", r.URL.Path)
		writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
	}
}
