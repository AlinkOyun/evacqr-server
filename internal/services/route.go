// Package services: прикладные сценарии поверх репозитория.
package services

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"qrevac/internal/repositories"
	"qrevac/internal/routing"
)

const (
	RouteTypeDemo = "demonstration"
	// DemoLabel выводится рядом с любым рассчитанным маршрутом.
	DemoLabel = "Демонстрационный маршрут: рассчитан алгоритмом по условным данным датчиков. " +
		"Это не подтверждённый маршрут эвакуации. Следуйте указаниям персонала, спасателей и официальному плану эвакуации."
	NotFoundMessage = "Алгоритм не нашёл проходимого маршрута по имеющимся данным. " +
		"Следуйте указаниям персонала и официальному плану эвакуации."
)

// RouteSegment — часть маршрута на одном этаже (координаты плана этого этажа).
type RouteSegment struct {
	FloorID     int64        `json:"floor_id"`
	FloorNumber int          `json:"floor_number"`
	Points      [][2]float64 `json:"points"`
}

type RouteExit struct {
	NodeID      int64  `json:"node_id"`
	Name        string `json:"name"`
	FloorID     int64  `json:"floor_id"`
	FloorNumber int    `json:"floor_number"`
}

type RouteResponse struct {
	RouteType        string         `json:"route_type"`
	Label            string         `json:"label"`
	Found            bool           `json:"found"`
	Message          string         `json:"message"`
	Segments         []RouteSegment `json:"segments"`
	Exit             *RouteExit     `json:"exit,omitempty"`
	Length           float64        `json:"length"`
	Cost             float64        `json:"cost"`
	ExcludedPassages int            `json:"excluded_passages"`
	Penalized        int            `json:"penalized_passages"`
	SimulationActive bool           `json:"simulation_active"`
	CalculatedAt     time.Time      `json:"calculated_at"`
}

var ErrQRNotFound = errors.New("QR-код не найден или отключён")

type cached struct {
	at     time.Time
	input  routing.Input
	levels map[int64]int
}

// RouteService рассчитывает демонстрационные маршруты.
type RouteService struct {
	repo   *repositories.Repo
	log    *slog.Logger
	active func() int64 // id активной сессии симуляции (0 — нет)
	params routing.Params

	mu    sync.Mutex
	cache map[int64]cached
}

func NewRouteService(repo *repositories.Repo, log *slog.Logger, active func() int64) *RouteService {
	return &RouteService{repo: repo, log: log, active: active, params: routing.DefaultParams(), cache: map[int64]cached{}}
}

// load собирает наблюдаемые данные здания. Результат кэшируется на секунду, чтобы
// десятки посетителей не создавали десятки запросов к БД.
func (s *RouteService) load(ctx context.Context, buildingID int64) (routing.Input, error) {
	s.mu.Lock()
	if c, ok := s.cache[buildingID]; ok && time.Since(c.at) < time.Second {
		s.mu.Unlock()
		return c.input, nil
	}
	s.mu.Unlock()

	nodes, err := s.repo.BuildingNodes(ctx, buildingID)
	if err != nil {
		return routing.Input{}, err
	}
	edges, err := s.repo.BuildingEdges(ctx, buildingID)
	if err != nil {
		return routing.Input{}, err
	}
	sensors, err := s.repo.BuildingSensors(ctx, buildingID)
	if err != nil {
		return routing.Input{}, err
	}
	hazards, err := s.repo.BuildingHazards(ctx, buildingID)
	if err != nil {
		return routing.Input{}, err
	}
	floors, err := s.repo.ListFloors(ctx, buildingID)
	if err != nil {
		return routing.Input{}, err
	}

	in := routing.Input{}
	for _, f := range floors {
		in.Span = math.Max(in.Span, math.Max(f.PlanWidth, f.PlanHeight))
	}
	for _, n := range nodes {
		in.Nodes = append(in.Nodes, routing.Node{ID: n.ID, FloorID: n.FloorID, Level: n.Level, X: n.X, Y: n.Y, Type: n.Type, Name: n.Name})
	}
	for _, e := range edges {
		in.Edges = append(in.Edges, routing.Edge{ID: e.ID, A: e.FromNodeID, B: e.ToNodeID, Length: e.Length, Width: e.Width,
			BaseWeight: e.BaseWeight, Blocked: e.State == "blocked", Congested: e.State == "congested"})
	}
	for _, sn := range sensors {
		in.Sensors = append(in.Sensors, routing.SensorObs{FloorID: sn.FloorID, X: sn.X, Y: sn.Y, Radius: sn.Radius, State: sn.State,
			Temp: sn.LastTemp, Smoke: sn.LastSmoke, Flame: sn.LastFlame})
	}
	for _, h := range hazards {
		in.Hazards = append(in.Hazards, routing.Hazard{FloorID: h.FloorID, Points: h.Geometry.Points, Level: h.Level, Source: h.Source})
	}

	s.mu.Lock()
	s.cache[buildingID] = cached{at: time.Now(), input: in}
	s.mu.Unlock()
	return in, nil
}

// Calculate строит демонстрационный маршрут от QR-точки до ближайшего по стоимости выхода.
func (s *RouteService) Calculate(ctx context.Context, qrToken string) (RouteResponse, error) {
	resp := RouteResponse{RouteType: RouteTypeDemo, Label: DemoLabel, Segments: []RouteSegment{}, CalculatedAt: time.Now().UTC()}
	sessionID := s.active()
	resp.SimulationActive = sessionID != 0

	p, err := s.repo.GetQRPointByToken(ctx, strings.ToUpper(strings.TrimSpace(qrToken)))
	if err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return resp, ErrQRNotFound
		}
		return resp, err
	}
	if !p.IsActive {
		return resp, ErrQRNotFound
	}
	in, err := s.load(ctx, p.BuildingID)
	if err != nil {
		return resp, err
	}

	res := routing.Route(in, routing.Point{FloorID: p.FloorID, X: p.X, Y: p.Y}, s.params)
	resp.ExcludedPassages, resp.Penalized = res.Excluded, res.Penalized
	if !res.Found {
		resp.Message = NotFoundMessage
		if res.Reason != "" {
			resp.Message = res.Reason + ". " + NotFoundMessage
		}
		s.logCalc(ctx, sessionID, p.ID, resp, nil)
		return resp, nil
	}

	byID := make(map[int64]routing.Node, len(in.Nodes))
	for _, n := range in.Nodes {
		byID[n.ID] = n
	}
	floors, err := s.repo.ListFloors(ctx, p.BuildingID)
	if err != nil {
		return resp, err
	}
	number := make(map[int64]int, len(floors))
	for _, f := range floors {
		number[f.ID] = f.Number
	}

	// Путь начинается в QR-точке; новый сегмент начинается при смене этажа.
	seg := RouteSegment{FloorID: p.FloorID, FloorNumber: number[p.FloorID], Points: [][2]float64{{p.X, p.Y}}}
	for _, id := range res.Path {
		n := byID[id]
		if n.FloorID != seg.FloorID {
			resp.Segments = append(resp.Segments, seg)
			seg = RouteSegment{FloorID: n.FloorID, FloorNumber: number[n.FloorID]}
		}
		seg.Points = append(seg.Points, [2]float64{n.X, n.Y})
	}
	resp.Segments = append(resp.Segments, seg)

	exit := byID[res.Exit]
	resp.Exit = &RouteExit{NodeID: exit.ID, Name: exit.Name, FloorID: exit.FloorID, FloorNumber: number[exit.FloorID]}
	resp.Found, resp.Length, resp.Cost = true, math.Round(res.Length*10) / 10, math.Round(res.Cost*10) / 10
	resp.Message = "Маршрут к ближайшему выходу рассчитан по текущим данным. Он может измениться."
	s.logCalc(ctx, sessionID, p.ID, resp, res.Path)
	return resp, nil
}

// logCalc пишет расчёт в журнал только во время симуляции (для разбора экспериментов).
func (s *RouteService) logCalc(ctx context.Context, sessionID, qrID int64, r RouteResponse, path []int64) {
	if sessionID == 0 {
		return
	}
	if path == nil {
		path = []int64{}
	}
	if err := s.repo.LogRouteCalculation(ctx, sessionID, qrID, r.Found, r.Cost, path); err != nil {
		s.log.Warn("журнал расчёта маршрута", "err", err)
	}
}
