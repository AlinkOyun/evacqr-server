// Package models содержит структуры данных, общие для слоёв приложения.
package models

import "time"

type Building struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Address     string    `json:"address"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

// Floor: PlanWidth/PlanHeight задают систему координат плана (единицы SVG).
type Floor struct {
	ID            int64      `json:"id"`
	BuildingID    int64      `json:"building_id"`
	Number        int        `json:"number"`
	Name          string     `json:"name"`
	PlanWidth     float64    `json:"plan_width"`
	PlanHeight    float64    `json:"plan_height"`
	HasPlan       bool       `json:"has_plan"`
	PlanVersion   int        `json:"plan_version"`
	PlanUpdatedAt *time.Time `json:"plan_updated_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

type QRPoint struct {
	ID          int64     `json:"id"`
	FloorID     int64     `json:"floor_id"`
	BuildingID  int64     `json:"building_id"`
	Token       string    `json:"token"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	X           float64   `json:"x"`
	Y           float64   `json:"y"`
	IsActive    bool      `json:"is_active"`
	URL         string    `json:"url"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// QRLookup — ответ публичного разрешения QR-токена.
type QRLookup struct {
	Point    QRPoint  `json:"point"`
	Floor    Floor    `json:"floor"`
	Building Building `json:"building"`
}

type Stats struct {
	Buildings int `json:"buildings"`
	Floors    int `json:"floors"`
	Plans     int `json:"plans"`
	QRPoints  int `json:"qr_points"`
	Sensors   int `json:"sensors"`
	Cameras   int `json:"cameras"`
	Nodes     int `json:"nodes"`
	Edges     int `json:"edges"`
}
