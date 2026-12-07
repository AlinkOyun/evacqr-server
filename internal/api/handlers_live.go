package api

import (
	"errors"
	"net/http"

	"qrevac/internal/devices"
	"qrevac/internal/models"
	"qrevac/internal/repositories"
	"qrevac/internal/sensors"
	"qrevac/internal/services"
	"qrevac/internal/simulation"
)

// ---------- маршруты (гость) ----------

// calcRoute рассчитывает ДЕМОНСТРАЦИОННЫЙ маршрут от QR-точки. Доступен гостю; ответ всегда помечен типом маршрута.
func (s *Server) calcRoute(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	s.routeLim.fail(ip)
	if s.routeLim.blocked(ip) {
		w.Header().Set("Retry-After", "60")
		writeErr(w, http.StatusTooManyRequests, "Слишком много запросов маршрута. Повторите через минуту.")
		return
	}
	var in struct {
		QRToken string `json:"qr_token"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if clean(in.QRToken) == "" || len(in.QRToken) > 64 {
		writeErr(w, http.StatusBadRequest, "Укажите qr_token")
		return
	}
	resp, err := s.routes.Calculate(r.Context(), in.QRToken)
	switch {
	case errors.Is(err, services.ErrQRNotFound):
		writeErr(w, http.StatusNotFound, "QR-код не найден или отключён")
	case err != nil:
		s.log.Error("расчёт маршрута", "err", err)
		writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
	default:
		writeJSON(w, http.StatusOK, resp)
	}
}

// ---------- симуляция (администратор) ----------

type simStartInput struct {
	BuildingID  int64    `json:"building_id"`
	FloorID     int64    `json:"floor_id"`
	X           float64  `json:"x"`
	Y           float64  `json:"y"`
	Intensity   *float64 `json:"intensity"`
	Ventilation *float64 `json:"ventilation"`
	Speed       *float64 `json:"speed"`
}

func inRange(v, lo, hi float64) bool { return finite(v) && v >= lo && v <= hi }

func (s *Server) simStart(w http.ResponseWriter, r *http.Request) {
	var in simStartInput
	if !decodeJSON(w, r, &in) {
		return
	}
	floor, err := s.repo.GetFloor(r.Context(), in.FloorID)
	if err != nil || floor.BuildingID != in.BuildingID {
		writeErr(w, http.StatusBadRequest, "Укажите здание и этаж очага")
		return
	}
	if !validPoint(in.X, in.Y, floor.PlanWidth, floor.PlanHeight) {
		writeErr(w, http.StatusBadRequest, pointMsg(floor.PlanWidth, floor.PlanHeight))
		return
	}
	p := simulation.Params{FloorID: in.FloorID, X: in.X, Y: in.Y, Intensity: 1, Ventilation: 0, Speed: 5}
	if in.Intensity != nil {
		p.Intensity = *in.Intensity
	}
	if in.Ventilation != nil {
		p.Ventilation = *in.Ventilation
	}
	if in.Speed != nil {
		p.Speed = *in.Speed
	}
	switch {
	case !inRange(p.Intensity, 0.2, 3):
		writeErr(w, http.StatusBadRequest, "Интенсивность — от 0.2 до 3")
		return
	case !inRange(p.Ventilation, 0, 1):
		writeErr(w, http.StatusBadRequest, "Вентиляция — от 0 до 1")
		return
	case !inRange(p.Speed, 1, 30):
		writeErr(w, http.StatusBadRequest, "Скорость — от 1 до 30 секунд модельного времени в секунду")
		return
	}
	switch err := s.sim.Start(r.Context(), sessionFrom(r).User.ID, in.BuildingID, p); {
	case errors.Is(err, simulation.ErrActive):
		writeErr(w, http.StatusConflict, "Симуляция уже запущена. Остановите её или поставьте на паузу.")
	case errors.Is(err, simulation.ErrNoNodes):
		writeErr(w, http.StatusBadRequest, "На выбранном этаже нет узлов графа. Постройте граф в редакторе.")
	case err != nil:
		s.log.Error("запуск симуляции", "err", err)
		writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
	default:
		s.log.Info("симуляция запущена", "building", in.BuildingID, "floor", in.FloorID, "user", sessionFrom(r).User.Username)
		writeJSON(w, http.StatusOK, s.sim.State())
	}
}

func (s *Server) simControl(op func(*simulation.Manager, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := op(s.sim, r)
		switch {
		case errors.Is(err, simulation.ErrNotActive), errors.Is(err, simulation.ErrNotPaused):
			writeErr(w, http.StatusConflict, err.Error())
		case err != nil:
			s.log.Error("управление симуляцией", "err", err)
			writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
		default:
			writeJSON(w, http.StatusOK, s.sim.State())
		}
	}
}

type simStateResponse struct {
	Status     simulation.Status      `json:"status"`
	SessionID  int64                  `json:"session_id"`
	BuildingID int64                  `json:"building_id"`
	Params     *simulation.Params     `json:"params,omitempty"`
	Time       float64                `json:"time"`
	Ignited    int                    `json:"ignited"`
	Origin     *simulation.NodeState  `json:"origin,omitempty"`
	Zones      []simulation.Zone      `json:"zones"`
	Nodes      []simulation.NodeState `json:"nodes"`
	Sensors    []models.Sensor        `json:"sensors"`
	Events     []models.SimEvent      `json:"events"`
}

// simState отдаёт состояние симуляции; с ?floor_id=N — зоны, узлы и датчики этого этажа.
func (s *Server) simState(w http.ResponseWriter, r *http.Request) {
	st := s.sim.State()
	out := simStateResponse{Status: st.Status, SessionID: st.SessionID, BuildingID: st.BuildingID, Params: st.Params,
		Zones: []simulation.Zone{}, Nodes: []simulation.NodeState{}, Sensors: []models.Sensor{}, Events: []models.SimEvent{}}

	var floorID int64
	if v := r.URL.Query().Get("floor_id"); v != "" {
		id, ok := parseID(v)
		if !ok {
			writeErr(w, http.StatusBadRequest, "Некорректный floor_id")
			return
		}
		floorID = id
	}
	if st.Snapshot != nil {
		out.Time, out.Ignited = st.Snapshot.Time, st.Snapshot.Ignited
		origin := st.Snapshot.Origin
		out.Origin = &origin
		for _, z := range st.Snapshot.Zones {
			if floorID == 0 || z.FloorID == floorID {
				out.Zones = append(out.Zones, z)
			}
		}
		for _, n := range st.Snapshot.Nodes {
			if floorID != 0 && n.FloorID == floorID {
				out.Nodes = append(out.Nodes, n)
			}
		}
	}
	if floorID != 0 {
		list, err := s.repo.ListSensors(r.Context(), floorID)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
		out.Sensors = list
	}
	if st.SessionID != 0 {
		ev, err := s.repo.ListSimEvents(r.Context(), st.SessionID, 30)
		if err != nil {
			s.repoErr(w, r, err, "", "")
			return
		}
		out.Events = ev
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- устройства ----------

// requireDevice аутентифицирует устройство по токену (Authorization: Bearer) и проверяет право на операцию.
func (s *Server) requireDevice(op string, next func(http.ResponseWriter, *http.Request, models.DeviceAuth)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok, ok := devices.FromHeader(r.Header.Get("Authorization"))
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeErr(w, http.StatusUnauthorized, "Требуется токен устройства")
			return
		}
		dev, err := s.repo.DeviceByTokenHash(r.Context(), devices.Hash(tok))
		if errors.Is(err, repositories.ErrNotFound) {
			writeErr(w, http.StatusUnauthorized, "Недействительный или отозванный токен")
			return
		}
		if err != nil {
			s.log.Error("проверка токена устройства", "err", err)
			writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
			return
		}
		if !dev.IsActive {
			writeErr(w, http.StatusForbidden, "Устройство отключено")
			return
		}
		if !dev.Allows(op) {
			writeErr(w, http.StatusForbidden, "Операция не разрешена для этого устройства")
			return
		}
		key := "d:" + dev.DeviceID
		s.devLim.fail(key)
		if s.devLim.blocked(key) {
			w.Header().Set("Retry-After", "60")
			writeErr(w, http.StatusTooManyRequests, "Слишком частые запросы")
			return
		}
		s.repo.TouchCredential(r.Context(), dev.CredentialID)
		next(w, r, dev)
	}
}

// deviceReadings принимает показание датчика. Датчик не может указать, к какому объекту относится
// показание: привязка берётся из его токена.
func (s *Server) deviceReadings(w http.ResponseWriter, r *http.Request, dev models.DeviceAuth) {
	var in struct {
		Temperature *float64 `json:"temperature"`
		Smoke       *float64 `json:"smoke"`
		Flame       *float64 `json:"flame"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	reading := sensors.Reading{Temperature: in.Temperature, Smoke: in.Smoke, Flame: in.Flame}
	if msg := sensors.Validate(reading); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	_, state, err := s.sensors.Ingest(r.Context(), dev.SensorID, reading, "sensor")
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"state": state})
}

// deviceStatus принимает сообщение о работоспособности: {"status": "ok" | "fault"}.
func (s *Server) deviceStatus(w http.ResponseWriter, r *http.Request, dev models.DeviceAuth) {
	var in struct {
		Status string `json:"status"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Status != "ok" && in.Status != "fault" {
		writeErr(w, http.StatusBadRequest, "status: ok или fault")
		return
	}
	if err := s.sensors.SetFault(r.Context(), dev.SensorID, in.Status == "fault"); err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	list, err := s.repo.ListDevices(r.Context())
	if err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// issueDevice выдаёт (или перевыпускает) токен устройства датчика. Прежние токены отзываются.
func (s *Server) issueDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SensorID int64 `json:"sensor_id"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if _, err := s.repo.GetSensor(r.Context(), in.SensorID); err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	token, hash, err := devices.NewToken()
	if err != nil {
		s.log.Error("генерация токена", "err", err)
		writeErr(w, http.StatusInternalServerError, "Внутренняя ошибка")
		return
	}
	dev, err := s.repo.IssueDevice(r.Context(), in.SensorID, hash)
	if err != nil {
		s.repoErr(w, r, err, "Этот идентификатор устройства уже используется другим датчиком", "")
		return
	}
	s.log.Info("выдан токен устройства", "device", dev.DeviceID, "user", sessionFrom(r).User.Username)
	writeJSON(w, http.StatusCreated, map[string]any{
		"device": dev, "token": token,
		"note": "Токен показывается один раз. Сохраните его в настройках устройства; прежние токены этого устройства отозваны.",
	})
}

func (s *Server) revokeDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.repo.RevokeDevice(r.Context(), id); err != nil {
		s.repoErr(w, r, err, "", "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
