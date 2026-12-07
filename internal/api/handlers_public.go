package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"qrevac/internal/models"
	"qrevac/internal/rasterimg"
)

func (s *Server) listBuildings(w http.ResponseWriter, r *http.Request) {
	list, err := s.repo.ListBuildings(r.Context())
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) listFloors(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.repo.GetBuilding(r.Context(), id); err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	list, err := s.repo.ListFloors(r.Context(), id)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) getFloor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	f, err := s.repo.GetFloor(r.Context(), id)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// getPlan отдаёт очищенный SVG или проверенное растровое изображение. Заголовки запрещают исполнение чего-либо, даже если
// файл открыть напрямую; в интерфейсе он подключается через <image>, где скрипты не работают.
func (s *Server) getPlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rel, sha, err := s.repo.PlanFile(r.Context(), id)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	abs, ok := s.safePath(rel)
	if !ok {
		s.log.Error("путь плана вне каталога данных", "path", rel)
		writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		s.log.Error("открытие файла плана", "err", err, "path", abs)
		writeErr(w, http.StatusNotFound, "Файл плана не найден")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
		return
	}
	// Тип определяется по расширению сохранённого файла (его выбирает сервер при загрузке).
	ctype, name := "image/svg+xml", "plan.svg"
	if ext := strings.ToLower(filepath.Ext(abs)); ext != ".svg" {
		m, ok := rasterimg.MIMEByExt(ext)
		if !ok {
			s.log.Error("неизвестный тип файла плана", "path", abs)
			writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
			return
		}
		ctype, name = m, "plan"+ext
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox")
	h.Set("ETag", `"`+sha+`"`)
	h.Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, name, st.ModTime(), f)
}

// safePath возвращает абсолютный путь внутри каталога данных.
func (s *Server) safePath(rel string) (string, bool) {
	base, err := filepath.Abs(s.cfg.DataDir)
	if err != nil {
		return "", false
	}
	abs := filepath.Join(base, filepath.Clean("/"+rel))
	if !strings.HasPrefix(abs, base+string(filepath.Separator)) {
		return "", false
	}
	return abs, true
}

// resolveQR превращает токен QR-кода в здание, этаж и координаты точки.
func (s *Server) resolveQR(w http.ResponseWriter, r *http.Request) {
	token := strings.ToUpper(strings.TrimSpace(r.PathValue("token")))
	if token == "" || len(token) > 64 {
		writeErr(w, http.StatusNotFound, "QR-код не найден")
		return
	}
	p, err := s.repo.GetQRPointByToken(r.Context(), token)
	if err != nil || !p.IsActive {
		if err != nil && !isNotFound(err) {
			s.repoErr(w, r, err, "", "")
			return
		}
		writeErr(w, http.StatusNotFound, "QR-код не найден или отключён")
		return
	}
	f, err := s.repo.GetFloor(r.Context(), p.FloorID)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	b, err := s.repo.GetBuilding(r.Context(), f.BuildingID)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	p.URL = s.pointURL(p)
	writeJSON(w, http.StatusOK, models.QRLookup{Point: p, Floor: f, Building: b})
}
