package simulation

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

type Status string

const (
	Idle    Status = "idle"
	Running Status = "running"
	Paused  Status = "paused"
	Stopped Status = "stopped"
)

var (
	ErrActive    = errors.New("симуляция уже запущена")
	ErrNotActive = errors.New("симуляция не запущена")
	ErrNotPaused = errors.New("симуляция не на паузе")
)

type SensorRef struct {
	ID      int64
	FloorID int64
	X, Y    float64
}

type SensorValue struct{ Temperature, Smoke, Flame float64 }

// Backend — то, что менеджеру нужно от остальной системы. Показания датчиков уходят через
// Ingest — тот же путь, которым в систему попадают показания реальных устройств.
type Backend interface {
	LoadTopology(ctx context.Context, buildingID int64) (Topology, []SensorRef, error)
	Ingest(ctx context.Context, sensorID int64, v SensorValue) (oldState, newState string, err error)
	StartSession(ctx context.Context, buildingID, userID int64, p Params) (int64, error)
	SetSessionStatus(ctx context.Context, sessionID int64, status string) error
	LogEvent(ctx context.Context, sessionID int64, simTime float64, kind string, detail map[string]any)
	ResetSensors(ctx context.Context, buildingID int64) error
}

// State — состояние симуляции для API.
type State struct {
	Status     Status    `json:"status"`
	SessionID  int64     `json:"session_id"`
	BuildingID int64     `json:"building_id"`
	Params     *Params   `json:"params,omitempty"`
	Snapshot   *Snapshot `json:"snapshot,omitempty"`
}

// Manager управляет единственной активной симуляцией.
type Manager struct {
	b   Backend
	log *slog.Logger

	mu         sync.Mutex
	status     Status
	eng        *Engine
	params     Params
	buildingID int64
	sessionID  int64
	sensors    []SensorRef
	cancel     context.CancelFunc
}

func NewManager(b Backend, log *slog.Logger) *Manager {
	return &Manager{b: b, log: log, status: Idle}
}

func (m *Manager) active() bool { return m.status == Running || m.status == Paused }

// Start запускает новую симуляцию: поджигает узел у точки (X, Y) этажа и начинает цикл.
func (m *Manager) Start(ctx context.Context, userID, buildingID int64, p Params) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active() {
		return ErrActive
	}
	topo, sensors, err := m.b.LoadTopology(ctx, buildingID)
	if err != nil {
		return err
	}
	eng, err := NewEngine(topo, p, time.Now().UnixNano())
	if err != nil {
		return err
	}
	id, err := m.b.StartSession(ctx, buildingID, userID, p)
	if err != nil {
		return err
	}
	m.eng, m.params, m.buildingID, m.sessionID, m.sensors, m.status = eng, p, buildingID, id, sensors, Running
	loopCtx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel

	origin := eng.OriginNode()
	m.b.LogEvent(ctx, id, 0, "ignition", map[string]any{
		"node_id": origin.ID, "floor_id": origin.FloorID, "x": p.X, "y": p.Y,
		"intensity": p.Intensity, "ventilation": p.Ventilation, "speed": p.Speed,
	})
	go m.loop(loopCtx)
	return nil
}

func (m *Manager) Pause(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status != Running {
		return ErrNotActive
	}
	m.status = Paused
	m.b.LogEvent(ctx, m.sessionID, m.eng.Time(), "paused", map[string]any{})
	return m.b.SetSessionStatus(ctx, m.sessionID, "paused")
}

func (m *Manager) Resume(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status != Paused {
		return ErrNotPaused
	}
	m.status = Running
	m.b.LogEvent(ctx, m.sessionID, m.eng.Time(), "resumed", map[string]any{})
	return m.b.SetSessionStatus(ctx, m.sessionID, "running")
}

// Stop останавливает симуляцию. Последнее состояние остаётся доступным до сброса.
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.active() {
		return ErrNotActive
	}
	return m.stopLocked(ctx)
}

func (m *Manager) stopLocked(ctx context.Context) error {
	m.cancel()
	m.status = Stopped
	m.b.LogEvent(ctx, m.sessionID, m.eng.Time(), "stopped", map[string]any{})
	return m.b.SetSessionStatus(ctx, m.sessionID, "stopped")
}

// Reset останавливает симуляцию (если идёт), забывает модель и возвращает датчики в исходное состояние.
func (m *Manager) Reset(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active() {
		if err := m.stopLocked(ctx); err != nil {
			return err
		}
	}
	building := m.buildingID
	m.eng, m.status, m.sessionID, m.sensors = nil, Idle, 0, nil
	if building == 0 {
		return nil
	}
	return m.b.ResetSensors(ctx, building)
}

// ActiveSession возвращает id активной сессии (0, если симуляции нет).
func (m *Manager) ActiveSession() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active() {
		return m.sessionID
	}
	return 0
}

func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := State{Status: m.status, SessionID: m.sessionID, BuildingID: m.buildingID}
	if m.eng != nil {
		p := m.params
		snap := m.eng.Snapshot()
		st.Params, st.Snapshot = &p, &snap
	}
	return st
}

func (m *Manager) loop(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.tick(ctx)
		}
	}
}

// tick продвигает модель и отправляет показания всех датчиков здания.
func (m *Manager) tick(ctx context.Context) {
	type update struct {
		id int64
		v  SensorValue
	}
	m.mu.Lock()
	if m.status != Running || m.eng == nil {
		m.mu.Unlock()
		return
	}
	m.eng.Step(m.params.Speed)
	simTime := m.eng.Time()
	fresh := m.eng.TakeFresh()
	sid := m.sessionID
	updates := make([]update, 0, len(m.sensors))
	for _, s := range m.sensors {
		t, sm, fl := m.eng.SensorValue(s.FloorID, s.X, s.Y)
		updates = append(updates, update{s.ID, SensorValue{Temperature: t, Smoke: sm, Flame: fl}})
	}
	m.mu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for _, id := range fresh {
		m.b.LogEvent(cctx, sid, simTime, "node_ignited", map[string]any{"node_id": id})
	}
	for _, u := range updates {
		oldState, newState, err := m.b.Ingest(cctx, u.id, u.v)
		if err != nil {
			m.log.Warn("симуляция: показание не принято", "sensor", u.id, "err", err)
			continue
		}
		if oldState != newState {
			m.b.LogEvent(cctx, sid, simTime, "sensor_state", map[string]any{"sensor_id": u.id, "from": oldState, "to": newState})
		}
	}
}
