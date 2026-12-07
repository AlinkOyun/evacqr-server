package simulation

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
)

func chain(blockMiddle bool) Topology {
	return Topology{
		Scale: 100,
		Nodes: []Node{
			{ID: 1, FloorID: 1, Level: 1, X: 0, Y: 0}, {ID: 2, FloorID: 1, Level: 1, X: 100, Y: 0},
			{ID: 3, FloorID: 1, Level: 1, X: 200, Y: 0}, {ID: 4, FloorID: 1, Level: 1, X: 300, Y: 0},
		},
		Edges: []Edge{
			{A: 1, B: 2, Length: 100, Width: 1.2},
			{A: 2, B: 3, Length: 100, Width: 1.2, Blocked: blockMiddle},
			{A: 3, B: 4, Length: 100, Width: 1.2},
		},
	}
}

func params() Params { return Params{FloorID: 1, X: 0, Y: 0, Intensity: 1, Ventilation: 0, Speed: 1} }

func run(e *Engine, seconds int) {
	for i := 0; i < seconds; i++ {
		e.Step(1)
	}
}

func byID(s Snapshot, id int64) NodeState {
	for _, n := range s.Nodes {
		if n.ID == id {
			return n
		}
	}
	return NodeState{}
}

func TestIgnitionSnapsToNearestNodeOnFloor(t *testing.T) {
	topo := chain(false)
	topo.Nodes = append(topo.Nodes, Node{ID: 9, FloorID: 2, Level: 2, X: 295, Y: 5})
	e, err := NewEngine(topo, Params{FloorID: 1, X: 290, Y: 10, Intensity: 1}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if e.OriginNode().ID != 4 {
		t.Errorf("очаг должен быть в узле 4 (этаж 1), а не 9 (другой этаж): %d", e.OriginNode().ID)
	}
	if got := e.TakeFresh(); len(got) != 1 || got[0] != 4 {
		t.Errorf("TakeFresh: %v", got)
	}
	if got := e.TakeFresh(); len(got) != 0 {
		t.Errorf("повторный TakeFresh должен быть пуст: %v", got)
	}
}

func TestNewEngineErrors(t *testing.T) {
	if _, err := NewEngine(Topology{}, params(), 1); err != ErrNoNodes {
		t.Errorf("пустая топология: %v", err)
	}
	if _, err := NewEngine(chain(false), Params{FloorID: 7}, 1); err != ErrNoNodes {
		t.Errorf("этаж без узлов: %v", err)
	}
}

func TestFireSpreadsAlongGraph(t *testing.T) {
	e, _ := NewEngine(chain(false), params(), 1)
	run(e, 100)
	s := e.Snapshot()
	if s.Ignited < 2 || s.Ignited > 3 {
		t.Errorf("через 100 с ожидалось 2–3 горящих узла, получено %d", s.Ignited)
	}
	if byID(s, 4).Fire != 0 {
		t.Error("дальний узел не должен гореть так рано")
	}
	run(e, 150)
	if got := e.Snapshot().Ignited; got != 4 {
		t.Errorf("через 250 с должны гореть все узлы, получено %d", got)
	}
	if got := e.TakeFresh(); len(got) != 4 {
		t.Errorf("TakeFresh должен вернуть все загоревшиеся узлы: %v", got)
	}
}

func TestBlockedPassageSlowsSpread(t *testing.T) {
	open, _ := NewEngine(chain(false), params(), 1)
	closed, _ := NewEngine(chain(true), params(), 1)
	run(open, 250)
	run(closed, 250)
	if open.Snapshot().Ignited != 4 {
		t.Fatalf("при открытых проходах горят все узлы: %d", open.Snapshot().Ignited)
	}
	if closed.Snapshot().Ignited != 2 {
		t.Errorf("закрытая дверь должна задержать огонь: горит %d узлов", closed.Snapshot().Ignited)
	}
}

func TestVentilationClearsSmokeButFeedsFire(t *testing.T) {
	topo := Topology{Scale: 100, Nodes: []Node{{ID: 1, FloorID: 1, Level: 1}, {ID: 2, FloorID: 1, Level: 1, X: 100}},
		Edges: []Edge{{A: 1, B: 2, Length: 100, Width: 1.2}}}
	calm, _ := NewEngine(topo, Params{FloorID: 1, Intensity: 1, Ventilation: 0}, 1)
	vent, _ := NewEngine(topo, Params{FloorID: 1, Intensity: 1, Ventilation: 1}, 1)
	run(calm, 120)
	run(vent, 120)
	sc, sv := byID(calm.Snapshot(), 2).Smoke, byID(vent.Snapshot(), 2).Smoke
	if sc < sv+20 {
		t.Errorf("вентиляция должна заметно снижать задымление: без неё %.1f, с ней %.1f", sc, sv)
	}
	c60, _ := NewEngine(topo, Params{FloorID: 1, Intensity: 1, Ventilation: 0}, 1)
	v60, _ := NewEngine(topo, Params{FloorID: 1, Intensity: 1, Ventilation: 1}, 1)
	run(c60, 30)
	run(v60, 30)
	if byID(v60.Snapshot(), 1).Fire <= byID(c60.Snapshot(), 1).Fire {
		t.Error("вентиляция должна подпитывать огонь")
	}
}

func stairs(originLevel int) Topology {
	f1, f2 := int64(1), int64(2)
	var nodes []Node
	if originLevel == 1 {
		nodes = []Node{{ID: 1, FloorID: f1, Level: 1, X: 0}, {ID: 2, FloorID: f1, Level: 1, X: 100},
			{ID: 3, FloorID: f2, Level: 2, X: 100}, {ID: 4, FloorID: f2, Level: 2, X: 200}}
	} else {
		nodes = []Node{{ID: 1, FloorID: f2, Level: 2, X: 0}, {ID: 2, FloorID: f2, Level: 2, X: 100},
			{ID: 3, FloorID: f1, Level: 1, X: 100}, {ID: 4, FloorID: f1, Level: 1, X: 200}}
	}
	return Topology{Scale: 100, Nodes: nodes, Edges: []Edge{
		{A: 1, B: 2, Length: 100, Width: 1.2},
		{A: 2, B: 3, Length: 10, Width: 1.2, Transition: true},
		{A: 3, B: 4, Length: 100, Width: 1.2},
	}}
}

func TestSmokeRisesThroughStairs(t *testing.T) {
	low, _ := NewEngine(stairs(1), Params{FloorID: 1, X: 0, Intensity: 1}, 1)
	high, _ := NewEngine(stairs(2), Params{FloorID: 2, X: 0, Intensity: 1}, 1)
	run(low, 90)
	run(high, 90)
	up := byID(low.Snapshot(), 3).Smoke   // дым пришёл на этаж выше
	down := byID(high.Snapshot(), 3).Smoke // дым пришёл на этаж ниже
	if up <= 1.5*down {
		t.Errorf("дым должен подниматься по лестнице заметно охотнее, чем опускаться: вверх %.1f, вниз %.1f", up, down)
	}
}

func TestIntensityAcceleratesGrowth(t *testing.T) {
	topo := Topology{Scale: 100, Nodes: []Node{{ID: 1, FloorID: 1, Level: 1}}}
	slow, _ := NewEngine(topo, Params{FloorID: 1, Intensity: 0.5}, 1)
	fast, _ := NewEngine(topo, Params{FloorID: 1, Intensity: 2}, 1)
	run(slow, 60)
	run(fast, 60)
	if byID(fast.Snapshot(), 1).Fire <= byID(slow.Snapshot(), 1).Fire+0.2 {
		t.Error("интенсивность должна ускорять рост очага")
	}
}

func TestValuesStayInBounds(t *testing.T) {
	e, _ := NewEngine(stairs(1), Params{FloorID: 1, X: 0, Intensity: 3, Ventilation: 0.3}, 1)
	for i := 0; i < 40; i++ {
		e.Step(30) // большие шаги проверяют подразбиение
		for _, n := range e.Snapshot().Nodes {
			if n.Fire < 0 || n.Fire > 1 || n.Smoke < 0 || n.Smoke > 100 || n.Temp < ambient-1e-9 || n.Temp > 1000 {
				t.Fatalf("значение вне границ: %+v", n)
			}
		}
	}
	if e.Time() != 1200 {
		t.Errorf("модельное время %v, ожидалось 1200", e.Time())
	}
}

func TestSensorValuesFollowTheModel(t *testing.T) {
	e, _ := NewEngine(chain(false), params(), 1)
	run(e, 100)
	temp, smoke, flame := e.SensorValue(1, 0, 0) // у очага
	if temp < 200 || smoke < 5 || flame < 0.5 {
		t.Errorf("у очага: temp=%.1f smoke=%.1f flame=%.2f", temp, smoke, flame)
	}
	ft, _, ff := e.SensorValue(1, 300, 0) // у дальнего конца
	if ft > 80 || ff > 0.1 {
		t.Errorf("вдали: temp=%.1f flame=%.2f", ft, ff)
	}
	if t0, s0, f0 := e.SensorValue(5, 0, 0); t0 != ambient || s0 != 0 || f0 != 0 {
		t.Error("на этаже без узлов — фоновые значения")
	}
}

func TestDeterministicWithSameSeed(t *testing.T) {
	a, _ := NewEngine(chain(false), params(), 42)
	b, _ := NewEngine(chain(false), params(), 42)
	run(a, 50)
	run(b, 50)
	ta, sa, fa := a.SensorValue(1, 50, 0)
	tb, sb, fb := b.SensorValue(1, 50, 0)
	if ta != tb || sa != sb || fa != fb {
		t.Error("при одинаковом seed результаты должны совпадать")
	}
}

func TestSnapshotZones(t *testing.T) {
	e, _ := NewEngine(chain(false), params(), 1)
	run(e, 60)
	s := e.Snapshot()
	var fire, smoke bool
	for _, z := range s.Zones {
		if z.Radius <= 0 || z.Level < 1 || z.Level > 4 {
			t.Errorf("некорректная зона: %+v", z)
		}
		fire = fire || z.Kind == "fire"
		smoke = smoke || z.Kind == "smoke"
	}
	if !fire || !smoke {
		t.Errorf("ожидались зоны огня и дыма: %+v", s.Zones)
	}
	if s.Origin.ID != 1 {
		t.Errorf("очаг: %+v", s.Origin)
	}
}

// ---------- менеджер ----------

type fakeBackend struct {
	mu        sync.Mutex
	ingested  map[int64]int
	events    []string
	statuses  []string
	resets    int
	sessionID int64
}

func (f *fakeBackend) LoadTopology(context.Context, int64) (Topology, []SensorRef, error) {
	return chain(false), []SensorRef{{ID: 10, FloorID: 1, X: 0, Y: 0}, {ID: 11, FloorID: 1, X: 300, Y: 0}}, nil
}
func (f *fakeBackend) Ingest(_ context.Context, id int64, _ SensorValue) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ingested == nil {
		f.ingested = map[int64]int{}
	}
	f.ingested[id]++
	return "normal", "alarm", nil
}
func (f *fakeBackend) StartSession(context.Context, int64, int64, Params) (int64, error) {
	f.sessionID++
	return f.sessionID, nil
}
func (f *fakeBackend) SetSessionStatus(_ context.Context, _ int64, s string) error {
	f.mu.Lock()
	f.statuses = append(f.statuses, s)
	f.mu.Unlock()
	return nil
}
func (f *fakeBackend) LogEvent(_ context.Context, _ int64, _ float64, kind string, _ map[string]any) {
	f.mu.Lock()
	f.events = append(f.events, kind)
	f.mu.Unlock()
}
func (f *fakeBackend) ResetSensors(context.Context, int64) error { f.resets++; return nil }

func TestManagerLifecycle(t *testing.T) {
	fb := &fakeBackend{}
	m := NewManager(fb, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()
	p := Params{FloorID: 1, Intensity: 1, Speed: 10}

	if m.State().Status != Idle {
		t.Fatal("начальное состояние — idle")
	}
	if err := m.Pause(ctx); err != ErrNotActive {
		t.Errorf("пауза без запуска: %v", err)
	}
	if err := m.Start(ctx, 1, 5, p); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx, 1, 5, p); err != ErrActive {
		t.Errorf("повторный запуск: %v", err)
	}
	if m.ActiveSession() == 0 {
		t.Error("активная сессия должна быть известна")
	}

	m.tick(ctx)
	if fb.ingested[10] != 1 || fb.ingested[11] != 1 {
		t.Errorf("каждый датчик получает показание на каждом тике: %v", fb.ingested)
	}
	if st := m.State(); st.Snapshot == nil || st.Snapshot.Time != 10 {
		t.Errorf("модельное время должно продвинуться на Speed: %+v", st.Snapshot)
	}

	if err := m.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	m.tick(ctx)
	if fb.ingested[10] != 1 {
		t.Error("на паузе показания не отправляются")
	}
	if err := m.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Resume(ctx); err != ErrNotPaused {
		t.Errorf("возобновление без паузы: %v", err)
	}
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if m.State().Status != Stopped || m.State().Snapshot == nil {
		t.Error("после остановки состояние остаётся доступным")
	}
	if m.ActiveSession() != 0 {
		t.Error("после остановки активной сессии нет")
	}
	m.tick(ctx)
	if fb.ingested[10] != 1 {
		t.Error("после остановки показания не отправляются")
	}
	if err := m.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if m.State().Status != Idle || m.State().Snapshot != nil || fb.resets != 1 {
		t.Errorf("сброс: %+v, resets=%d", m.State(), fb.resets)
	}
	if err := m.Start(ctx, 1, 5, p); err != nil {
		t.Errorf("после сброса можно запускать снова: %v", err)
	}
	_ = m.Stop(ctx)

	hasEvent := func(k string) bool {
		for _, e := range fb.events {
			if e == k {
				return true
			}
		}
		return false
	}
	for _, k := range []string{"ignition", "node_ignited", "sensor_state", "paused", "resumed", "stopped"} {
		if !hasEvent(k) {
			t.Errorf("не записано событие %q (есть: %v)", k, fb.events)
		}
	}
}

func TestManagerResetWhileRunning(t *testing.T) {
	fb := &fakeBackend{}
	m := NewManager(fb, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()
	if err := m.Start(ctx, 1, 5, Params{FloorID: 1, Intensity: 1, Speed: 1}); err != nil {
		t.Fatal(err)
	}
	if err := m.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if m.State().Status != Idle || fb.resets != 1 {
		t.Errorf("сброс во время работы: %+v", m.State())
	}
	if len(fb.statuses) == 0 || fb.statuses[len(fb.statuses)-1] != "stopped" {
		t.Errorf("сессия должна быть закрыта: %v", fb.statuses)
	}
}
