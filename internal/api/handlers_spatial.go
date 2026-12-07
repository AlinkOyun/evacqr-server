package api

import (
	"net/http"

	"qrevac/internal/models"
)

const (
	dupDeviceMsg = "Это устройство уже привязано к другому объекту"
	dupEdgeMsg   = "Эти узлы уже соединены"
)

func (s *Server) listObjects(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.repo.GetFloor(r.Context(), id); err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	o, err := s.repo.FloorObjects(r.Context(), id)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) createObject(w http.ResponseWriter, r *http.Request) {
	floorID, ok := pathID(w, r)
	if !ok {
		return
	}
	var in objectInput
	if !decodeJSON(w, r, &in) {
		return
	}
	floor, err := s.repo.GetFloor(r.Context(), floorID)
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	pw, ph := floor.PlanWidth, floor.PlanHeight
	ctx := r.Context()

	var out any
	switch in.Kind {
	case "sensor":
		v, msg := in.sensor(pw, ph)
		if msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		v.FloorID = floorID
		out, err = s.repo.CreateSensor(ctx, v)
	case "camera":
		v, msg := in.camera(pw, ph)
		if msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		v.FloorID = floorID
		out, err = s.repo.CreateCamera(ctx, v)
	case "node":
		v, msg := in.node(pw, ph)
		if msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		v.FloorID = floorID
		out, err = s.repo.CreateNode(ctx, v)
	case "hazard":
		v, msg := in.hazard(pw, ph)
		if msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		v.FloorID = floorID
		out, err = s.repo.CreateHazard(ctx, v)
	case "edge":
		s.createEdge(w, r, &in)
		return
	default:
		writeErr(w, http.StatusBadRequest, "Неизвестный вид объекта")
		return
	}
	if err != nil {
		s.repoErr(w, r, err, dupDeviceMsg, "")
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// edgeNodes загружает концы ребра и проверяет допустимость соединения.
func (s *Server) edgeNodes(w http.ResponseWriter, r *http.Request, fromID, toID int64) (a, b models.NavNode, ok bool) {
	if fromID <= 0 || toID <= 0 || fromID == toID {
		writeErr(w, http.StatusBadRequest, "Выберите два разных узла")
		return
	}
	a, errA := s.repo.GetNode(r.Context(), fromID)
	b, errB := s.repo.GetNode(r.Context(), toID)
	if errA != nil || errB != nil {
		writeErr(w, http.StatusBadRequest, "Узел не найден")
		return
	}
	fa, err1 := s.repo.GetFloor(r.Context(), a.FloorID)
	fb, err2 := s.repo.GetFloor(r.Context(), b.FloorID)
	if err1 != nil || err2 != nil {
		writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
		return
	}
	if fa.BuildingID != fb.BuildingID {
		writeErr(w, http.StatusBadRequest, "Узлы должны принадлежать одному зданию")
		return
	}
	if a.FloorID != b.FloorID && (a.Type != "stairs" || b.Type != "stairs") {
		writeErr(w, http.StatusBadRequest, "Переход между этажами соединяет только узлы типа «Лестница»")
		return
	}
	return a, b, true
}

func (s *Server) createEdge(w http.ResponseWriter, r *http.Request, in *objectInput) {
	a, b, ok := s.edgeNodes(w, r, in.FromNodeID, in.ToNodeID)
	if !ok {
		return
	}
	length, width, base, state, msg := edgeParams(in, a, b, nil)
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	e, err := s.repo.CreateEdge(r.Context(), a.ID, b.ID, length, width, base, state)
	if err != nil {
		s.repoErr(w, r, err, dupEdgeMsg, "")
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

func (s *Server) updateObject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in objectInput
	if !decodeJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	var out any

	// floorOf возвращает размеры плана этажа объекта.
	floorOf := func(floorID int64) (float64, float64, bool) {
		f, err := s.repo.GetFloor(ctx, floorID)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return 0, 0, false
		}
		return f.PlanWidth, f.PlanHeight, true
	}

	switch r.PathValue("kind") {
	case "sensor":
		cur, err := s.repo.GetSensor(ctx, id)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
		pw, ph, ok := floorOf(cur.FloorID)
		if !ok {
			return
		}
		v, msg := in.sensor(pw, ph)
		if msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		v.ID = id
		out, err = s.repo.UpdateSensor(ctx, v)
		if err != nil {
			s.repoErr(w, r, err, dupDeviceMsg, "")
			return
		}
	case "camera":
		cur, err := s.repo.GetCamera(ctx, id)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
		pw, ph, ok := floorOf(cur.FloorID)
		if !ok {
			return
		}
		v, msg := in.camera(pw, ph)
		if msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		v.ID = id
		out, err = s.repo.UpdateCamera(ctx, v)
		if err != nil {
			s.repoErr(w, r, err, dupDeviceMsg, "")
			return
		}
	case "node":
		cur, err := s.repo.GetNode(ctx, id)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
		pw, ph, ok := floorOf(cur.FloorID)
		if !ok {
			return
		}
		v, msg := in.node(pw, ph)
		if msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		if cur.Type == "stairs" && v.Type != "stairs" {
			n, err := s.repo.CountTransitionEdges(ctx, id)
			if err != nil {
				s.repoErr(w, r, err, "", "")
				return
			}
			if n > 0 {
				writeErr(w, http.StatusConflict, "У лестницы есть переходы на другие этажи. Сначала удалите их.")
				return
			}
		}
		v.ID = id
		out, err = s.repo.UpdateNode(ctx, v)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
	case "edge":
		cur, err := s.repo.GetEdge(ctx, id)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
		a, errA := s.repo.GetNode(ctx, cur.FromNodeID)
		b, errB := s.repo.GetNode(ctx, cur.ToNodeID)
		if errA != nil || errB != nil {
			writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
			return
		}
		length, width, base, state, msg := edgeParams(&in, a, b, &cur)
		if msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		out, err = s.repo.UpdateEdge(ctx, id, length, width, base, state)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
	case "hazard":
		cur, err := s.repo.GetHazard(ctx, id)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
		pw, ph, ok := floorOf(cur.FloorID)
		if !ok {
			return
		}
		v, msg := in.hazard(pw, ph)
		if msg != "" {
			writeErr(w, http.StatusBadRequest, msg)
			return
		}
		v.ID = id
		out, err = s.repo.UpdateHazard(ctx, v)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
	default:
		writeErr(w, http.StatusNotFound, "Неизвестный вид объекта")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteObject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.repo.DeleteObject(r.Context(), r.PathValue("kind"), id); err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
