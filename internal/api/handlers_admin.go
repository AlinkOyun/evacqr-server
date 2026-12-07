package api

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/skip2/go-qrcode"

	"qrevac/internal/models"
	"qrevac/internal/rasterimg"
	"qrevac/internal/repositories"
	"qrevac/internal/svgsanitize"
)

func isNotFound(err error) bool { return errors.Is(err, repositories.ErrNotFound) }

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	st, err := s.repo.Stats(r.Context())
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// ---------- здания ----------

type buildingInput struct {
	Name        string `json:"name"`
	Address     string `json:"address"`
	Description string `json:"description"`
}

func (in *buildingInput) validate() string {
	in.Name, in.Address, in.Description = clean(in.Name), clean(in.Address), clean(in.Description)
	switch {
	case in.Name == "":
		return "Укажите название здания"
	case tooLong(in.Name, 200):
		return "Название не длиннее 200 символов"
	case tooLong(in.Address, 500):
		return "Адрес не длиннее 500 символов"
	case tooLong(in.Description, 2000):
		return "Описание не длиннее 2000 символов"
	}
	return ""
}

func (s *Server) createBuilding(w http.ResponseWriter, r *http.Request) {
	var in buildingInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	b, err := s.repo.CreateBuilding(r.Context(), in.Name, in.Address, in.Description)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	writeJSON(w, http.StatusCreated, b)
}

func (s *Server) updateBuilding(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in buildingInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	b, err := s.repo.UpdateBuilding(r.Context(), id, in.Name, in.Address, in.Description)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) deleteBuilding(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.repo.DeleteBuilding(r.Context(), id); err != nil {
		s.repoErr(w, r, err, "", "Нельзя удалить здание, пока в нём есть этажи. Сначала удалите этажи.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- этажи ----------

type floorInput struct {
	Number     int     `json:"number"`
	Name       string  `json:"name"`
	PlanWidth  float64 `json:"plan_width"`
	PlanHeight float64 `json:"plan_height"`
}

func (in *floorInput) validate() string {
	in.Name = clean(in.Name)
	switch {
	case in.Number < -50 || in.Number > 300:
		return "Номер этажа должен быть от -50 до 300"
	case tooLong(in.Name, 100):
		return "Название этажа не длиннее 100 символов"
	case !validDim(in.PlanWidth) || !validDim(in.PlanHeight):
		return "Ширина и высота плана должны быть положительными числами (до 1 000 000)"
	}
	return ""
}

const dupFloorMsg = "Этаж с таким номером в этом здании уже есть"

func (s *Server) createFloor(w http.ResponseWriter, r *http.Request) {
	buildingID, ok := pathID(w, r)
	if !ok {
		return
	}
	var in floorInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if _, err := s.repo.GetBuilding(r.Context(), buildingID); err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	f, err := s.repo.CreateFloor(r.Context(), buildingID, in.Number, in.Name, in.PlanWidth, in.PlanHeight)
	if err != nil {
		s.repoErr(w, r, err, dupFloorMsg, "")
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

func (s *Server) updateFloor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in floorInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	// Нельзя уменьшить план так, чтобы QR-точки оказались за его границами.
	out, err := s.repo.CountPointsOutside(r.Context(), id, in.PlanWidth, in.PlanHeight)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	if out > 0 {
		writeErr(w, http.StatusConflict,
			fmt.Sprintf("За новыми границами плана оказались бы объекты (%d): QR-точки, датчики, камеры или узлы. Сначала переместите их.", out))
		return
	}
	f, err := s.repo.UpdateFloor(r.Context(), id, in.Number, in.Name, in.PlanWidth, in.PlanHeight)
	if err != nil {
		s.repoErr(w, r, err, dupFloorMsg, "")
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (s *Server) deleteFloor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	err := s.repo.DeleteFloor(r.Context(), id)
	if err != nil {
		s.repoErr(w, r, err, "", "Нельзя удалить этаж, пока на нём есть QR-точки или другие объекты (датчики, камеры, узлы, опасные зоны). Сначала удалите их в редакторе.")
		return
	}
	if dir, ok := s.safePath(filepath.Join("plans", fmt.Sprintf("floor-%d", id))); ok {
		if err := os.RemoveAll(dir); err != nil {
			s.log.Warn("не удалось удалить файлы планов этажа", "floor", id, "err", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- планы ----------

// planFile — готовый к сохранению файл плана (очищенный SVG или проверенное растровое изображение).
type planFile struct {
	Data          []byte
	Width, Height float64
	Ext           string
}

// looksLikeSVG: SVG — это XML, то есть после необязательного BOM и пробелов начинается с «<».
// Все поддерживаемые растровые форматы начинаются с бинарной сигнатуры.
func looksLikeSVG(data []byte) bool {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	data = bytes.TrimLeft(data, " \t\r\n")
	// UTF-16 SVG тоже отклоняем в санитайзере с понятным сообщением
	return len(data) > 0 && (data[0] == '<' || bytes.HasPrefix(data, []byte{0xFF, 0xFE}) || bytes.HasPrefix(data, []byte{0xFE, 0xFF}))
}

// uploadPlan: POST создаёт план (если его ещё нет), PUT заменяет существующий.
func (s *Server) uploadPlan(replace bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		floor, err := s.repo.GetFloor(r.Context(), id)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
		if !replace && floor.HasPlan {
			writeErr(w, http.StatusConflict, "У этажа уже есть план. Используйте замену.")
			return
		}
		if replace && !floor.HasPlan {
			writeErr(w, http.StatusNotFound, "У этажа ещё нет плана. Загрузите его.")
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadBytes+(1<<20))
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("Файл не получен или превышает %d МБ", s.cfg.MaxUploadBytes>>20))
			return
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, s.cfg.MaxUploadBytes+1))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "Не удалось прочитать файл")
			return
		}
		if int64(len(data)) > s.cfg.MaxUploadBytes {
			writeErr(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Файл больше %d МБ", s.cfg.MaxUploadBytes>>20))
			return
		}

		// Формат определяется по содержимому, а не по расширению или Content-Type,
		// которые задаёт клиент: SVG очищается, растровые форматы проверяются по заголовку.
		var res planFile
		if looksLikeSVG(data) {
			clean, err := svgsanitize.Sanitize(bytes.NewReader(data))
			if err != nil {
				var se *svgsanitize.Error
				if errors.As(err, &se) {
					s.log.Warn("SVG отклонён", "floor", id, "reason", se.Msg, "file", hdr.Filename)
					writeErr(w, http.StatusUnprocessableEntity, se.Msg)
					return
				}
				writeErr(w, http.StatusBadRequest, "Не удалось обработать SVG")
				return
			}
			res = planFile{Data: clean.Data, Width: clean.Width, Height: clean.Height, Ext: ".svg"}
		} else {
			info, err := rasterimg.Inspect(data)
			if err != nil {
				var re *rasterimg.Error
				if errors.As(err, &re) {
					s.log.Warn("изображение плана отклонено", "floor", id, "reason", re.Msg, "file", hdr.Filename)
					writeErr(w, http.StatusUnprocessableEntity, re.Msg)
					return
				}
				writeErr(w, http.StatusBadRequest, "Не удалось обработать изображение")
				return
			}
			res = planFile{Data: data, Width: info.Width, Height: info.Height, Ext: info.Ext}
		}
		sum := sha256.Sum256(res.Data)
		sha := hex.EncodeToString(sum[:])

		write := func(version int) (string, error) {
			rel := filepath.Join("plans", fmt.Sprintf("floor-%d", id), fmt.Sprintf("v%d-%s%s", version, sha[:8], res.Ext))
			abs, ok := s.safePath(rel)
			if !ok {
				return "", errors.New("недопустимый путь")
			}
			if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
				return "", err
			}
			tmp := abs + ".tmp"
			if err := os.WriteFile(tmp, res.Data, 0o640); err != nil {
				return "", err
			}
			if err := os.Rename(tmp, abs); err != nil {
				_ = os.Remove(tmp)
				return "", err
			}
			return rel, nil
		}

		name := filepath.Base(hdr.Filename)
		if tooLong(name, 200) {
			name = string([]rune(name)[:200])
		}
		_, path, err := s.repo.SavePlan(r.Context(), id, sessionFrom(r).User.ID, name, int64(len(res.Data)), sha,
			res.Width, res.Height, write)
		if err != nil {
			if path != "" {
				if abs, ok := s.safePath(path); ok {
					_ = os.Remove(abs)
				}
			}
			s.repoErr(w, r, err, "", "")
			return
		}

		updated, err := s.repo.GetFloor(r.Context(), id)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
		resp := map[string]any{"floor": updated}
		if n, err := s.repo.CountPointsOutside(r.Context(), id, updated.PlanWidth, updated.PlanHeight); err == nil && n > 0 {
			resp["warning"] = fmt.Sprintf("После загрузки %d объектов (QR-точки, датчики, камеры, узлы) оказались за границами плана. Проверьте их положение в редакторе.", n)
		}
		s.log.Info("план загружен", "floor", id, "version", updated.PlanVersion, "bytes", len(res.Data), "user", sessionFrom(r).User.Username)
		writeJSON(w, http.StatusOK, resp)
	}
}

func (s *Server) deletePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.repo.DeletePlan(r.Context(), id); err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- QR-точки ----------

const tokenAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // без похожих символов: 0/O, 1/I

func newToken() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = tokenAlphabet[int(b[i])%len(tokenAlphabet)]
	}
	return "QR-" + string(b), nil
}

func (s *Server) pointURL(p models.QRPoint) string {
	return fmt.Sprintf("%s/building/%d/floor/%d/point/%s", s.cfg.PublicBaseURL, p.BuildingID, p.FloorID, p.Token)
}

func (s *Server) withURL(p models.QRPoint) models.QRPoint {
	p.URL = s.pointURL(p)
	return p
}

type qrInput struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	IsActive    *bool   `json:"is_active"`
}

func (in *qrInput) validate(w, h float64) string {
	in.Name, in.Description = clean(in.Name), clean(in.Description)
	switch {
	case tooLong(in.Name, 200):
		return "Название точки не длиннее 200 символов"
	case tooLong(in.Description, 1000):
		return "Описание точки не длиннее 1000 символов"
	case !validPoint(in.X, in.Y, w, h):
		return fmt.Sprintf("Координаты должны лежать внутри плана: 0…%g по X и 0…%g по Y", w, h)
	}
	return ""
}

func (s *Server) listQRPoints(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.repo.GetFloor(r.Context(), id); err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	list, err := s.repo.ListQRPoints(r.Context(), id)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	for i := range list {
		list[i] = s.withURL(list[i])
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) createQRPoint(w http.ResponseWriter, r *http.Request) {
	floorID, ok := pathID(w, r)
	if !ok {
		return
	}
	var in qrInput
	if !decodeJSON(w, r, &in) {
		return
	}
	floor, err := s.repo.GetFloor(r.Context(), floorID)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	if msg := in.validate(floor.PlanWidth, floor.PlanHeight); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	active := in.IsActive == nil || *in.IsActive
	for attempt := 0; attempt < 5; attempt++ {
		token, err := newToken()
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
		p, err := s.repo.CreateQRPoint(r.Context(), floorID, token, in.Name, in.Description, in.X, in.Y, active)
		if errors.Is(err, repositories.ErrDuplicate) {
			continue // коллизия токена — пробуем другой
		}
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
		writeJSON(w, http.StatusCreated, s.withURL(p))
		return
	}
	writeErr(w, http.StatusInternalServerError, "Не удалось сгенерировать уникальный токен")
}

func (s *Server) updateQRPoint(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in qrInput
	if !decodeJSON(w, r, &in) {
		return
	}
	cur, err := s.repo.GetQRPoint(r.Context(), id)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	floor, err := s.repo.GetFloor(r.Context(), cur.FloorID)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	if msg := in.validate(floor.PlanWidth, floor.PlanHeight); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	active := cur.IsActive
	if in.IsActive != nil {
		active = *in.IsActive
	}
	p, err := s.repo.UpdateQRPoint(r.Context(), id, in.Name, in.Description, in.X, in.Y, active)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	writeJSON(w, http.StatusOK, s.withURL(p))
}

func (s *Server) deleteQRPoint(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.repo.DeleteQRPoint(r.Context(), id); err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// qrImage возвращает PNG с QR-кодом; ?download=1 — как вложение для печати.
func (s *Server) qrImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := s.repo.GetQRPoint(r.Context(), id)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	size := 512
	if v, err := strconv.Atoi(r.URL.Query().Get("size")); err == nil && v >= 128 && v <= 2048 {
		size = v
	}
	png, err := qrcode.Encode(s.pointURL(p), qrcode.Medium, size)
	if err != nil {
		s.log.Error("генерация QR", "err", err)
		writeErr(w, http.StatusInternalServerError, "Не удалось создать QR-код")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.png"`, p.Token))
	}
	_, _ = w.Write(png)
}
