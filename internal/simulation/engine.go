// Package simulation: упрощённая модель распространения условного пожара по графу здания.
//
// Модель дискретная и намеренно простая. Огонь передаётся по проходам графа (коридоры, двери,
// лестницы) пропорционально их проводимости; дым диффундирует по тем же проходам, поднимается
// по лестницам и уносится вентиляцией; температура следует за огнём и дымом. Модель служит для
// демонстрации и исследования алгоритмов и не является расчётом реальной пожарной обстановки.
package simulation

import (
	"errors"
	"math"
	"math/rand"
)

const (
	heatRate    = 0.06  // скорость передачи тепла соседям (1/с при полном огне и проводимости 1)
	growthRate  = 0.025 // скорость роста очага (1/с)
	smokeProd   = 2.5   // выработка дыма при полном огне (ед. шкалы 0…100 в секунду)
	baseDecay   = 0.004 // естественное убывание дыма (1/с)
	ventDecay   = 0.03  // дополнительное убывание дыма при полной вентиляции (1/с)
	smokeDiff   = 0.2   // скорость выравнивания дыма между соседями
	fireSpreads = 0.15  // минимальная интенсивность очага, при которой он греет соседей
	maxSubstep  = 0.5   // максимальный шаг интегрирования, с
	ambient     = 20.0  // температура окружающей среды, °C
	riseFactor  = 1.5   // во сколько раз сильнее дым стремится вверх по лестнице
)

var ErrNoNodes = errors.New("на этаже нет узлов графа")

type Node struct {
	ID      int64
	FloorID int64
	Level   int // номер этажа; больший — выше
	X, Y    float64
	Type    string
}

type Edge struct {
	A, B       int64
	Length     float64
	Width      float64
	Blocked    bool // закрытая дверь / заблокированный проход: проводимость резко снижена
	Transition bool // переход между этажами (лестница)
}

type Topology struct {
	Nodes []Node
	Edges []Edge
	Scale float64 // характерная длина прохода (единицы плана)
}

// Params — параметры запуска.
type Params struct {
	FloorID     int64   `json:"floor_id"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	Intensity   float64 `json:"intensity"`   // скорость роста очага, 0.2…3 (1 — обычная)
	Ventilation float64 `json:"ventilation"` // 0…1: вынос дыма, но и подпитка огня
	Speed       float64 `json:"speed"`       // секунд модельного времени за секунду реального
}

type link struct {
	to int
	c  float64
}

// pipe — канал диффузии дыма; для перехода a — нижний этаж, b — верхний.
type pipe struct {
	a, b       int
	c          float64
	transition bool
}

type Engine struct {
	topo    Topology
	params  Params
	scale   float64
	idx     map[int64]int
	adj     [][]link
	pipes   []pipe
	fire    []float64
	smoke   []float64
	temp    []float64
	heat    []float64
	ignited []bool
	fresh   []int64
	origin  int
	time    float64
	rng     *rand.Rand
}

func clamp(v, lo, hi float64) float64 { return math.Min(hi, math.Max(lo, v)) }

// coupling — проводимость прохода для огня и дыма.
func coupling(e Edge, scale float64) float64 {
	lenF := 1 / (1 + e.Length/scale)
	if e.Transition {
		lenF = 0.5
	}
	c := lenF * clamp(e.Width/1.2, 0.5, 1.5)
	if e.Blocked {
		c *= 0.15
	}
	return c
}

// NewEngine создаёт модель и поджигает ближайший к (X, Y) узел указанного этажа.
func NewEngine(t Topology, p Params, seed int64) (*Engine, error) {
	if len(t.Nodes) == 0 {
		return nil, ErrNoNodes
	}
	scale := t.Scale
	if scale <= 0 {
		scale = 100
	}
	n := len(t.Nodes)
	e := &Engine{
		topo: t, params: p, scale: scale, idx: make(map[int64]int, n), adj: make([][]link, n),
		fire: make([]float64, n), smoke: make([]float64, n), temp: make([]float64, n),
		heat: make([]float64, n), ignited: make([]bool, n), origin: -1, rng: rand.New(rand.NewSource(seed)),
	}
	for i, nd := range t.Nodes {
		e.idx[nd.ID] = i
		e.temp[i] = ambient
	}
	for _, ed := range t.Edges {
		ia, ok1 := e.idx[ed.A]
		ib, ok2 := e.idx[ed.B]
		if !ok1 || !ok2 {
			continue
		}
		c := coupling(ed, scale)
		e.adj[ia] = append(e.adj[ia], link{ib, c})
		e.adj[ib] = append(e.adj[ib], link{ia, c})
		pp := pipe{a: ia, b: ib, c: c, transition: ed.Transition}
		if ed.Transition && t.Nodes[ia].Level > t.Nodes[ib].Level {
			pp.a, pp.b = ib, ia
		}
		e.pipes = append(e.pipes, pp)
	}
	bestD := math.Inf(1)
	for i, nd := range t.Nodes {
		if nd.FloorID != p.FloorID {
			continue
		}
		if d := math.Hypot(nd.X-p.X, nd.Y-p.Y); d < bestD {
			bestD, e.origin = d, i
		}
	}
	if e.origin < 0 {
		return nil, ErrNoNodes
	}
	e.ignited[e.origin] = true
	e.fire[e.origin] = 0.05
	e.fresh = append(e.fresh, t.Nodes[e.origin].ID)
	return e, nil
}

func (e *Engine) Time() float64      { return e.time }
func (e *Engine) OriginNode() Node   { return e.topo.Nodes[e.origin] }

// TakeFresh возвращает узлы, загоревшиеся с прошлого вызова.
func (e *Engine) TakeFresh() []int64 {
	out := e.fresh
	e.fresh = nil
	return out
}

// Step продвигает модель на dt секунд модельного времени.
func (e *Engine) Step(dt float64) {
	total := dt
	for dt > 1e-9 {
		h := math.Min(dt, maxSubstep)
		e.sub(h)
		dt -= h
	}
	e.time += total
}

func (e *Engine) sub(h float64) {
	n := len(e.fire)

	// 1. Перенос тепла: загоревшийся узел греет не загоревшихся соседей.
	for i := 0; i < n; i++ {
		if !e.ignited[i] || e.fire[i] < fireSpreads {
			continue
		}
		for _, l := range e.adj[i] {
			if !e.ignited[l.to] {
				e.heat[l.to] += l.c * e.fire[i] * heatRate * h
			}
		}
	}
	for i := 0; i < n; i++ {
		if !e.ignited[i] && e.heat[i] >= 1 {
			e.ignited[i] = true
			e.fire[i] = 0.05
			e.fresh = append(e.fresh, e.topo.Nodes[i].ID)
		}
	}

	// 2. Рост очагов. Вентиляция подпитывает огонь.
	g := growthRate * e.params.Intensity * (1 + 0.5*e.params.Ventilation)
	for i := 0; i < n; i++ {
		if e.ignited[i] {
			e.fire[i] = math.Min(1, e.fire[i]+g*(1-e.fire[i])*h)
		}
	}

	// 3. Дым: выработка, убывание, диффузия по проходам (вверх по лестницам — сильнее).
	next := make([]float64, n)
	copy(next, e.smoke)
	decay := baseDecay + ventDecay*e.params.Ventilation
	for i := 0; i < n; i++ {
		next[i] += smokeProd*e.fire[i]*h - e.smoke[i]*decay*h
	}
	for _, p := range e.pipes {
		raw := e.smoke[p.a] - e.smoke[p.b]
		if p.transition {
			raw = riseFactor*e.smoke[p.a] - e.smoke[p.b]
			if raw < 0 {
				raw *= 0.3
			}
		}
		flow := smokeDiff * p.c * raw * h
		next[p.a] -= flow
		next[p.b] += flow
	}
	for i := range next {
		next[i] = clamp(next[i], 0, 100)
	}
	e.smoke = next

	// 4. Температура следует за огнём, дымом и близостью соседнего очага.
	for i := 0; i < n; i++ {
		near := 0.0
		for _, l := range e.adj[i] {
			near = math.Max(near, l.c*e.fire[l.to])
		}
		target := ambient + 700*e.fire[i] + 0.5*e.smoke[i] + 120*near
		e.temp[i] += (target - e.temp[i]) * 0.15 * h
	}
}

// SensorValue возвращает «истинные» значения в точке датчика: от ближайшего узла его этажа
// с затуханием по расстоянию и небольшим шумом измерения.
func (e *Engine) SensorValue(floorID int64, x, y float64) (temp, smoke, flame float64) {
	best, bd := -1, math.Inf(1)
	for i, nd := range e.topo.Nodes {
		if nd.FloorID != floorID {
			continue
		}
		if d := math.Hypot(nd.X-x, nd.Y-y); d < bd {
			best, bd = i, d
		}
	}
	if best < 0 {
		return ambient, 0, 0
	}
	att := math.Exp(-bd / e.scale)
	temp = ambient + (e.temp[best]-ambient)*att + e.rng.NormFloat64()*0.4
	smoke = math.Max(0, e.smoke[best]*att+e.rng.NormFloat64()*0.3)
	flame = clamp(e.fire[best]*att*att, 0, 1)
	return temp, smoke, flame
}

type NodeState struct {
	ID      int64   `json:"id"`
	FloorID int64   `json:"floor_id"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Fire    float64 `json:"fire"`
	Smoke   float64 `json:"smoke"`
	Temp    float64 `json:"temp"`
}

// Zone — область для отображения на плане (условная графика).
type Zone struct {
	FloorID int64   `json:"floor_id"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Radius  float64 `json:"radius"`
	Kind    string  `json:"kind"` // fire | smoke
	Level   int     `json:"level"`
}

type Snapshot struct {
	Time    float64     `json:"time"`
	Origin  NodeState   `json:"origin"`
	Ignited int         `json:"ignited"`
	Nodes   []NodeState `json:"nodes"`
	Zones   []Zone      `json:"zones"`
}

func (e *Engine) Snapshot() Snapshot {
	s := Snapshot{Time: e.time, Nodes: make([]NodeState, 0, len(e.fire)), Zones: []Zone{}}
	for i, nd := range e.topo.Nodes {
		st := NodeState{ID: nd.ID, FloorID: nd.FloorID, X: nd.X, Y: nd.Y, Fire: e.fire[i], Smoke: e.smoke[i], Temp: e.temp[i]}
		s.Nodes = append(s.Nodes, st)
		if i == e.origin {
			s.Origin = st
		}
		if e.ignited[i] {
			s.Ignited++
		}
		if e.fire[i] >= 0.05 {
			s.Zones = append(s.Zones, Zone{FloorID: nd.FloorID, X: nd.X, Y: nd.Y, Radius: e.scale * (0.15 + 0.5*e.fire[i]),
				Kind: "fire", Level: 1 + int(e.fire[i]*3)})
		}
		if e.smoke[i] >= 15 {
			s.Zones = append(s.Zones, Zone{FloorID: nd.FloorID, X: nd.X, Y: nd.Y, Radius: e.scale * (0.3 + 0.9*e.smoke[i]/100),
				Kind: "smoke", Level: 1 + int(e.smoke[i]/34)})
		}
	}
	return s
}
