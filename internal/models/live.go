package models

import (
	"encoding/json"
	"time"
)

// LevelNode — узел графа с номером этажа (нужен для движения дыма вверх).
type LevelNode struct {
	NavNode
	Level int
}

type Device struct {
	ID             int64      `json:"id"`
	DeviceID       string     `json:"device_id"`
	Kind           string     `json:"kind"`
	SensorID       int64      `json:"sensor_id"`
	SensorName     string     `json:"sensor_name"`
	IsActive       bool       `json:"is_active"`
	AllowedOps     []string   `json:"allowed_ops"`
	HasActiveToken bool       `json:"has_active_token"`
	LastUsedAt     *time.Time `json:"last_used_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

// DeviceAuth — результат аутентификации устройства по токену.
type DeviceAuth struct {
	ID           int64
	DeviceID     string
	SensorID     int64
	IsActive     bool
	AllowedOps   []string
	CredentialID int64
}

func (d DeviceAuth) Allows(op string) bool {
	for _, o := range d.AllowedOps {
		if o == op {
			return true
		}
	}
	return false
}

type SimEvent struct {
	ID        int64           `json:"id"`
	SessionID int64           `json:"session_id"`
	SimTime   float64         `json:"sim_time"`
	Kind      string          `json:"kind"`
	Detail    json.RawMessage `json:"detail"`
	CreatedAt time.Time       `json:"created_at"`
}
