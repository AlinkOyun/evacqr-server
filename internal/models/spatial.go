package models

import "time"

type Sensor struct {
	ID            int64      `json:"id"`
	FloorID       int64      `json:"floor_id"`
	Name          string     `json:"name"`
	Type          string     `json:"type"`
	X             float64    `json:"x"`
	Y             float64    `json:"y"`
	Radius        float64    `json:"radius"`
	State         string     `json:"state"`
	DeviceID      *string    `json:"device_id"`
	LastValue     *float64   `json:"last_value"`
	LastReadingAt *time.Time `json:"last_reading_at"`
	LastTemp      *float64   `json:"last_temperature"`
	LastSmoke     *float64   `json:"last_smoke"`
	LastFlame     *float64   `json:"last_flame"`
	LastSource    *string    `json:"last_source"`
	CreatedAt     time.Time  `json:"created_at"`
}

type Camera struct {
	ID        int64     `json:"id"`
	FloorID   int64     `json:"floor_id"`
	Name      string    `json:"name"`
	X         float64   `json:"x"`
	Y         float64   `json:"y"`
	Direction float64   `json:"direction"`
	FOV       float64   `json:"fov"`
	Status    string    `json:"status"`
	DeviceID  *string   `json:"device_id"`
	CreatedAt time.Time `json:"created_at"`
}

type NavNode struct {
	ID        int64     `json:"id"`
	FloorID   int64     `json:"floor_id"`
	Name      string    `json:"name"`
	X         float64   `json:"x"`
	Y         float64   `json:"y"`
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"created_at"`
}

// NavEdge: поля From*/To* описывают концы ребра; разные этажи означают переход.
type NavEdge struct {
	ID              int64     `json:"id"`
	FromNodeID      int64     `json:"from_node_id"`
	ToNodeID        int64     `json:"to_node_id"`
	Length          float64   `json:"length"`
	Width           float64   `json:"width"`
	BaseWeight      float64   `json:"base_weight"`
	State           string    `json:"state"`
	FromFloorID     int64     `json:"from_floor_id"`
	ToFloorID       int64     `json:"to_floor_id"`
	FromFloorNumber int       `json:"from_floor_number"`
	ToFloorNumber   int       `json:"to_floor_number"`
	FromName        string    `json:"from_name"`
	ToName          string    `json:"to_name"`
	IsTransition    bool      `json:"is_transition"`
	CreatedAt       time.Time `json:"created_at"`
}

type Geometry struct {
	Type   string       `json:"type"`
	Points [][2]float64 `json:"points"`
}

type HazardZone struct {
	ID         int64     `json:"id"`
	FloorID    int64     `json:"floor_id"`
	Geometry   Geometry  `json:"geometry"`
	HazardType string    `json:"hazard_type"`
	Level      int       `json:"level"`
	Source     string    `json:"source"`
	CreatedAt  time.Time `json:"created_at"`
}

// FloorObjects — все пространственные объекты этажа (кроме QR-точек).
type FloorObjects struct {
	Sensors []Sensor     `json:"sensors"`
	Cameras []Camera     `json:"cameras"`
	Nodes   []NavNode    `json:"nodes"`
	Edges   []NavEdge    `json:"edges"`
	Hazards []HazardZone `json:"hazards"`
}
