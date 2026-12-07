package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"qrevac/internal/auth"
)

func (s *Server) setCookie(w http.ResponseWriter, value string, expires time.Time) {
	c := &http.Cookie{
		Name:     cookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	}
	if value == "" {
		c.MaxAge = -1
		c.Expires = time.Unix(0, 0)
	} else {
		c.Expires = expires
		c.MaxAge = int(time.Until(expires).Seconds())
	}
	http.SetCookie(w, c)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Username = clean(in.Username)
	if in.Username == "" || in.Password == "" || len(in.Password) > 1024 || len(in.Username) > 256 {
		writeErr(w, http.StatusBadRequest, "Введите логин и пароль")
		return
	}
	ukey, ikey := "u:"+strings.ToLower(in.Username), "i:"+clientIP(r)
	if s.userLim.blocked(ukey) || s.ipLim.blocked(ikey) {
		w.Header().Set("Retry-After", "900")
		writeErr(w, http.StatusTooManyRequests, "Слишком много неудачных попыток входа. Повторите через 15 минут.")
		return
	}
	user, err := s.auth.Authenticate(r.Context(), in.Username, in.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		s.userLim.fail(ukey)
		s.ipLim.fail(ikey)
		s.log.Warn("неудачный вход", "username", in.Username, "ip", clientIP(r))
		writeErr(w, http.StatusUnauthorized, "Неверный логин или пароль")
		return
	}
	if err != nil {
		s.log.Error("вход", "err", err)
		writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
		return
	}
	token, csrf, exp, err := s.auth.CreateSession(r.Context(), user.ID, r.UserAgent())
	if err != nil {
		s.log.Error("создание сессии", "err", err)
		writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
		return
	}
	s.userLim.reset(ukey)
	s.setCookie(w, token, exp)
	s.log.Info("вход выполнен", "user", user.Username, "ip", clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "csrf_token": csrf})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := s.auth.DeleteSession(r.Context(), c.Value); err != nil {
			s.log.Error("удаление сессии", "err", err)
		}
	}
	s.setCookie(w, "", time.Time{})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r)
	writeJSON(w, http.StatusOK, map[string]any{"user": sess.User, "csrf_token": sess.CSRFToken})
}
