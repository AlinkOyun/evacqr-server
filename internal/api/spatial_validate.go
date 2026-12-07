package api

import (
	"fmt"
	"math"
	"regexp"

	"qrevac/internal/models"
)

func toSet(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, i := range items {
		m[i] = true
	}
	return m
}

var (
	sensorTypes    = toSet("smoke", "heat", "flame", "co", "combined", "other")
	sensorStates   = toSet("normal", "warning", "alarm", "fault")
	cameraStatuses = toSet("active", "inactive", "fault")
	nodeTypes      = toSet("junction", "door", "exit", "stairs")
	edgeStates     = toSet("open", "congested", "blocked")
	hazardTypes    = toSet("fire", "smoke", "blocked", "chemical", "other")
	hazardSources  = toSet("admin", "sensor", "camera", "firefighter", "visitor", "simulation")
	deviceIDRe     = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

const (
	defaultTransitionLength = 10.0
	defaultEdgeWidth        = 1.2
	minEdgeLength           = 0.01
)

// objectInput — тело запроса для всех видов объектов; значимые поля зависят от Kind.
type objectInput struct {
	Kind        string       `json:"kind"`
	Name        string       `json:"name"`
	Type        string       `json:"type"`
	X           float64      `json:"x"`
	Y           float64      `json:"y"`
	Radius      *float64     `json:"radius"`
	State       string       `json:"state"`
	Status      string       `json:"status"`
	DeviceID    *string      `json:"device_id"`
	Direction   float64      `json:"direction"`
	FOV         *float64     `json:"fov"`
	FromNodeID  int64        `json:"from_node_id"`
	ToNodeID    int64        `json:"to_node_id"`
	Length      *float64     `json:"length"`
	Width       *float64     `json:"width"`
	BaseWeight  *float64     `json:"base_weight"`
	Points      [][2]float64 `json:"points"`
	HazardType  string       `json:"hazard_type"`
	Level       int          `json:"level"`
	Source      string       `json:"source"`
}

func normDevice(p *string) (*string, string) {
	if p == nil {
		return nil, ""
	}
	v := clean(*p)
	if v == "" {
		return nil, ""
	}
	if !deviceIDRe.MatchString(v) {
		return nil, "Идентификатор устройства: до 64 символов, только латиница, цифры, точка, дефис и подчёркивание"
	}
	return &v, ""
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func (in *objectInput) sensor(w, h float64) (models.Sensor, string) {
	var v models.Sensor
	v.Name = clean(in.Name)
	v.Type = orDefault(in.Type, "smoke")
	v.State = orDefault(in.State, "normal")
	v.X, v.Y = in.X, in.Y
	size := math.Max(w, h)
	v.Radius = math.Round(0.04*size*10) / 10
	if in.Radius != nil {
		v.Radius = *in.Radius
	}
	var msg string
	if v.DeviceID, msg = normDevice(in.DeviceID); msg != "" {
		return v, msg
	}
	switch {
	case tooLong(v.Name, 100):
		return v, "Название не длиннее 100 символов"
	case !sensorTypes[v.Type]:
		return v, "Неизвестный тип датчика"
	case !sensorStates[v.State]:
		return v, "Неизвестное состояние датчика"
	case !validPoint(v.X, v.Y, w, h):
		return v, pointMsg(w, h)
	case !finite(v.Radius) || v.Radius < 0 || v.Radius > size:
		return v, fmt.Sprintf("Радиус визуализации должен быть от 0 до %g", size)
	}
	return v, ""
}

func (in *objectInput) camera(w, h float64) (models.Camera, string) {
	var v models.Camera
	v.Name = clean(in.Name)
	v.Status = orDefault(in.Status, "active")
	v.X, v.Y, v.Direction, v.FOV = in.X, in.Y, in.Direction, 90
	if in.FOV != nil {
		v.FOV = *in.FOV
	}
	var msg string
	if v.DeviceID, msg = normDevice(in.DeviceID); msg != "" {
		return v, msg
	}
	switch {
	case tooLong(v.Name, 100):
		return v, "Название не длиннее 100 символов"
	case !cameraStatuses[v.Status]:
		return v, "Неизвестный статус камеры"
	case !validPoint(v.X, v.Y, w, h):
		return v, pointMsg(w, h)
	case !finite(v.Direction) || v.Direction < 0 || v.Direction >= 360:
		return v, "Направление обзора — от 0 до 359.9 градусов"
	case !finite(v.FOV) || v.FOV <= 0 || v.FOV > 360:
		return v, "Угол обзора — от 1 до 360 градусов"
	}
	return v, ""
}

func (in *objectInput) node(w, h float64) (models.NavNode, string) {
	v := models.NavNode{Name: clean(in.Name), Type: orDefault(in.Type, "junction"), X: in.X, Y: in.Y}
	switch {
	case tooLong(v.Name, 100):
		return v, "Название не длиннее 100 символов"
	case !nodeTypes[v.Type]:
		return v, "Неизвестный тип узла"
	case !validPoint(v.X, v.Y, w, h):
		return v, pointMsg(w, h)
	}
	return v, ""
}

func (in *objectInput) hazard(w, h float64) (models.HazardZone, string) {
	v := models.HazardZone{HazardType: in.HazardType, Level: in.Level, Source: orDefault(in.Source, "admin")}
	v.Geometry = models.Geometry{Type: "polygon", Points: in.Points}
	switch {
	case !hazardTypes[v.HazardType]:
		return v, "Неизвестный тип опасности"
	case v.Level < 1 || v.Level > 4:
		return v, "Уровень опасности — от 1 до 4"
	case !hazardSources[v.Source]:
		return v, "Неизвестный источник информации"
	case len(in.Points) < 3 || len(in.Points) > 200:
		return v, "Многоугольник должен содержать от 3 до 200 вершин"
	}
	for _, p := range in.Points {
		if !validPoint(p[0], p[1], w, h) {
			return v, pointMsg(w, h)
		}
	}
	return v, ""
}

func pointMsg(w, h float64) string {
	return fmt.Sprintf("Координаты должны лежать внутри плана: 0…%g по X и 0…%g по Y", w, h)
}

// edgeParams вычисляет параметры ребра. Внутри этажа длина всегда равна расстоянию между
// узлами; для перехода между этажами она задаётся вручную. cur — существующее ребро (при обновлении).
func edgeParams(in *objectInput, a, b models.NavNode, cur *models.NavEdge) (length, width, base float64, state, msg string) {
	sameFloor := a.FloorID == b.FloorID
	width, state = defaultEdgeWidth, "open"
	if cur != nil {
		width, state = cur.Width, cur.State
	}
	if in.Width != nil {
		width = *in.Width
	}
	if in.State != "" {
		state = in.State
	}
	switch {
	case sameFloor:
		length = math.Max(math.Hypot(a.X-b.X, a.Y-b.Y), minEdgeLength)
	case in.Length != nil:
		length = *in.Length
	case cur != nil:
		length = cur.Length
	default:
		length = defaultTransitionLength
	}
	switch {
	case cur != nil:
		base = cur.BaseWeight
	default:
		base = length
	}
	if in.BaseWeight != nil {
		base = *in.BaseWeight
	}
	switch {
	case !edgeStates[state]:
		msg = "Неизвестное состояние прохода"
	case !finite(width) || width <= 0 || width > 50:
		msg = "Ширина прохода — от 0 до 50 (в метрах)"
	case !finite(length) || length <= 0 || length > 1e6:
		msg = "Длина должна быть положительным числом"
	case !finite(base) || base < 0 || base > 1e9:
		msg = "Базовый вес — неотрицательное число"
	}
	return
}
