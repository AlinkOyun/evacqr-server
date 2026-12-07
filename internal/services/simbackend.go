package services

import (
	"context"
	"log/slog"
	"math"

	"qrevac/internal/repositories"
	"qrevac/internal/sensors"
	"qrevac/internal/simulation"
)

// SimBackend связывает менеджер симуляции с БД и сервисом приёма показаний.
type SimBackend struct {
	repo    *repositories.Repo
	sensors *sensors.Service
	log     *slog.Logger
}

func NewSimBackend(repo *repositories.Repo, s *sensors.Service, log *slog.Logger) *SimBackend {
	return &SimBackend{repo: repo, sensors: s, log: log}
}

func (b *SimBackend) LoadTopology(ctx context.Context, buildingID int64) (simulation.Topology, []simulation.SensorRef, error) {
	var topo simulation.Topology
	nodes, err := b.repo.BuildingNodes(ctx, buildingID)
	if err != nil {
		return topo, nil, err
	}
	edges, err := b.repo.BuildingEdges(ctx, buildingID)
	if err != nil {
		return topo, nil, err
	}
	sens, err := b.repo.BuildingSensors(ctx, buildingID)
	if err != nil {
		return topo, nil, err
	}
	floors, err := b.repo.ListFloors(ctx, buildingID)
	if err != nil {
		return topo, nil, err
	}

	for _, n := range nodes {
		topo.Nodes = append(topo.Nodes, simulation.Node{ID: n.ID, FloorID: n.FloorID, Level: n.Level, X: n.X, Y: n.Y, Type: n.Type})
	}
	var sum float64
	var cnt int
	for _, e := range edges {
		topo.Edges = append(topo.Edges, simulation.Edge{A: e.FromNodeID, B: e.ToNodeID, Length: e.Length, Width: e.Width,
			Blocked: e.State == "blocked", Transition: e.IsTransition})
		if !e.IsTransition {
			sum += e.Length
			cnt++
		}
	}
	// Характерная длина прохода: средняя длина рёбер, иначе доля размера плана.
	switch {
	case cnt > 0:
		topo.Scale = sum / float64(cnt)
	default:
		var span float64
		for _, f := range floors {
			span = math.Max(span, math.Max(f.PlanWidth, f.PlanHeight))
		}
		topo.Scale = 0.1 * span
	}
	topo.Scale = math.Max(topo.Scale, 1)

	refs := make([]simulation.SensorRef, 0, len(sens))
	for _, s := range sens {
		refs = append(refs, simulation.SensorRef{ID: s.ID, FloorID: s.FloorID, X: s.X, Y: s.Y})
	}
	return topo, refs, nil
}

// Ingest отправляет показание тем же путём, что и реальные устройства (sensors.Service.Ingest).
func (b *SimBackend) Ingest(ctx context.Context, sensorID int64, v simulation.SensorValue) (string, string, error) {
	t, s, f := v.Temperature, v.Smoke, v.Flame
	return b.sensors.Ingest(ctx, sensorID, sensors.Reading{Temperature: &t, Smoke: &s, Flame: &f}, "simulation")
}

func (b *SimBackend) StartSession(ctx context.Context, buildingID, userID int64, p simulation.Params) (int64, error) {
	return b.repo.CreateSimSession(ctx, buildingID, userID, p)
}

func (b *SimBackend) SetSessionStatus(ctx context.Context, sessionID int64, status string) error {
	return b.repo.SetSimSessionStatus(ctx, sessionID, status)
}

func (b *SimBackend) LogEvent(ctx context.Context, sessionID int64, simTime float64, kind string, detail map[string]any) {
	if err := b.repo.AddSimEvent(ctx, sessionID, simTime, kind, detail); err != nil {
		b.log.Warn("событие симуляции не записано", "kind", kind, "err", err)
	}
}

func (b *SimBackend) ResetSensors(ctx context.Context, buildingID int64) error {
	return b.repo.ResetSimulatedSensors(ctx, buildingID)
}
