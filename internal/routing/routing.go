// Package routing: демонстрационная маршрутизация по графу здания алгоритмом Дейкстры.
//
// Маршрут строится по НАБЛЮДАЕМЫМ данным (показания и состояния датчиков, опасные зоны,
// состояния проходов), а не по скрытой модели пожара. Результат — только демонстрационный
// маршрут: он не заменяет утверждённые маршруты эвакуации и указания ответственных служб.
package routing

import (
	"container/heap"
	"math"
	"sort"
)

type Node struct {
	ID      int64
	FloorID int64
	Level   int
	X, Y    float64
	Type    string
	Name    string
}

// Edge неориентированный. Blocked — проход заблокирован; Congested — скопление людей.
type Edge struct {
	ID         int64
	A, B       int64
	Length     float64
	Width      float64
	BaseWeight float64
	Blocked    bool
	Congested  bool
}

// SensorObs — датчик с его последними показаниями.
type SensorObs struct {
	FloorID int64
	X, Y    float64
	Radius  float64
	State   string // normal | warning | alarm | fault
	Temp    *float64
	Smoke   *float64
	Flame   *float64
}

type Hazard struct {
	FloorID int64
	Points  [][2]float64
	Level   int // 1…4
	Source  string
}

type Input struct {
	Nodes   []Node
	Edges   []Edge
	Sensors []SensorObs
	Hazards []Hazard
	Span    float64 // больший размер плана; задаёт зону влияния датчика
}

type Point struct {
	FloorID int64
	X, Y    float64
}

// Params — веса и пороги. Значения условные.
type Params struct {
	SmokeCritical float64 // задымление (0…100), при котором проход исключается
	TempCritical  float64 // °C
	FlameCritical float64 // 0…1
	SmokeWeight   float64
	TempWeight    float64
	FlameWeight   float64
	AlarmWeight   float64
	FaultWeight   float64
	CongestWeight float64
	ZoneWeight    float64
	StandardWidth float64
	StartNodes    int // сколько ближайших узлов рассматривать как точки входа в граф
}

func DefaultParams() Params {
	return Params{SmokeCritical: 80, TempCritical: 100, FlameCritical: 0.6,
		SmokeWeight: 3, TempWeight: 2, FlameWeight: 4, AlarmWeight: 0.5, FaultWeight: 0.1,
		CongestWeight: 0.75, ZoneWeight: 1.5, StandardWidth: 1.2, StartNodes: 3}
}

// Trust — уровень доверия к источнику информации (0…1).
// Единичное сообщение малодоверенного источника не делает проход непроходимым.
func Trust(source string) float64 {
	switch source {
	case "fire_automation", "firefighter":
		return 1
	case "admin":
		return 0.9
	case "sensor":
		return 0.8
	case "simulation":
		return 0.7
	case "camera":
		return 0.6
	case "visitor":
		return 0.2
	}
	return 0.3
}

// minTrustToExclude — минимальное доверие, при котором опасная зона высшего уровня исключает проход.
const minTrustToExclude = 0.5

const ambientTemp = 20.0

// Observation — наблюдаемая обстановка в узле.
type Observation struct {
	Smoke, Temp, Flame float64
	Alarm, Fault       bool
}

func (p Params) critical(o Observation) bool {
	return o.Smoke >= p.SmokeCritical || o.Temp >= p.TempCritical || o.Flame >= p.FlameCritical
}

// Observe собирает показания датчиков в зоне влияния каждого узла (того же этажа).
// Датчик без показаний даёт приближённую оценку по состоянию; неисправный — не даёт значений, но повышает неопределённость.
func Observe(in Input, p Params) map[int64]Observation {
	out := make(map[int64]Observation, len(in.Nodes))
	minInfl := 0.06 * in.Span
	for _, n := range in.Nodes {
		o := Observation{Temp: ambientTemp}
		for _, s := range in.Sensors {
			if s.FloorID != n.FloorID {
				continue
			}
			if math.Hypot(s.X-n.X, s.Y-n.Y) > math.Max(s.Radius, minInfl) {
				continue
			}
			switch s.State {
			case "fault":
				o.Fault = true
				continue
			case "alarm":
				o.Alarm = true
			}
			hasValues := s.Temp != nil || s.Smoke != nil || s.Flame != nil
			if hasValues {
				if s.Temp != nil {
					o.Temp = math.Max(o.Temp, *s.Temp)
				}
				if s.Smoke != nil {
					o.Smoke = math.Max(o.Smoke, *s.Smoke)
				}
				if s.Flame != nil {
					o.Flame = math.Max(o.Flame, *s.Flame)
				}
			} else if s.State == "alarm" {
				o.Smoke = math.Max(o.Smoke, 60)
			} else if s.State == "warning" {
				o.Smoke = math.Max(o.Smoke, 25)
			}
		}
		out[n.ID] = o
	}
	return out
}

// EdgeWeight: CurrentWeight = BaseWeight + HazardPenalty + CongestionPenalty + WidthPenalty.
// excluded=true — проход исключается из графа (блокировка или критическая опасность).
func EdgeWeight(e Edge, a, b Node, obs map[int64]Observation, hazards []Hazard, p Params) (weight float64, excluded bool) {
	base := e.BaseWeight
	if base <= 0 {
		base = e.Length
	}
	if e.Blocked {
		return 0, true
	}
	oa, ob := obs[a.ID], obs[b.ID]
	if p.critical(oa) || p.critical(ob) {
		return 0, true
	}

	smoke := (oa.Smoke + ob.Smoke) / 2
	temp := (oa.Temp + ob.Temp) / 2
	flame := math.Max(oa.Flame, ob.Flame)
	hazard := p.SmokeWeight*smoke/100 + p.TempWeight*math.Max(0, (temp-40)/60) + p.FlameWeight*flame
	if oa.Alarm || ob.Alarm {
		hazard += p.AlarmWeight
	}
	for _, o := range []Observation{oa, ob} {
		if o.Fault {
			hazard += p.FaultWeight
		}
	}

	if a.FloorID == b.FloorID {
		segA, segB := [2]float64{a.X, a.Y}, [2]float64{b.X, b.Y}
		for _, h := range hazards {
			if h.FloorID != a.FloorID || !segmentHitsPolygon(segA, segB, h.Points) {
				continue
			}
			tr := Trust(h.Source)
			if h.Level >= 4 && tr >= minTrustToExclude {
				return 0, true
			}
			hazard += float64(h.Level) * p.ZoneWeight * tr
		}
	}

	var congestion float64
	if e.Congested {
		congestion = p.CongestWeight * base
	}
	var width float64
	if e.Width > 0 && e.Width < p.StandardWidth {
		width = base * math.Min(2, p.StandardWidth/e.Width-1)
	}
	return base + hazard*base + congestion + width, false
}

// Result — итог расчёта.
type Result struct {
	Found     bool
	Reason    string // причина, если маршрут не найден
	Path      []int64
	EdgeIDs   []int64
	Cost      float64
	Length    float64 // геометрическая длина (единицы плана)
	Exit      int64
	StartNode int64
	Excluded  int // исключено проходов
	Penalized int // проходов с надбавкой к весу
}

type arc struct {
	to     int
	w      float64
	length float64
	edge   int64
}

type item struct {
	node int
	dist float64
}
type queue []item

func (q queue) Len() int            { return len(q) }
func (q queue) Less(i, j int) bool  { return q[i].dist < q[j].dist }
func (q queue) Swap(i, j int)       { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(x any)         { *q = append(*q, x.(item)) }
func (q *queue) Pop() any           { old := *q; n := len(old); it := old[n-1]; *q = old[:n-1]; return it }

// Route ищет самый дешёвый маршрут от точки start (QR-точка) до ближайшего по стоимости выхода.
func Route(in Input, start Point, p Params) Result {
	var res Result
	if len(in.Nodes) == 0 {
		res.Reason = "В здании нет узлов графа маршрутизации"
		return res
	}
	idx := make(map[int64]int, len(in.Nodes))
	for i, n := range in.Nodes {
		idx[n.ID] = i
	}
	obs := Observe(in, p)

	adj := make([][]arc, len(in.Nodes))
	for _, e := range in.Edges {
		ia, ok1 := idx[e.A]
		ib, ok2 := idx[e.B]
		if !ok1 || !ok2 {
			continue
		}
		w, ex := EdgeWeight(e, in.Nodes[ia], in.Nodes[ib], obs, in.Hazards, p)
		if ex {
			res.Excluded++
			continue
		}
		base := e.BaseWeight
		if base <= 0 {
			base = e.Length
		}
		if w > base+1e-9 {
			res.Penalized++
		}
		adj[ia] = append(adj[ia], arc{to: ib, w: w, length: e.Length, edge: e.ID})
		adj[ib] = append(adj[ib], arc{to: ia, w: w, length: e.Length, edge: e.ID})
	}

	// Точки входа в граф: ближайшие к QR-точке узлы её этажа.
	type cand struct {
		i int
		d float64
	}
	var cands []cand
	for i, n := range in.Nodes {
		if n.FloorID == start.FloorID {
			cands = append(cands, cand{i, math.Hypot(n.X-start.X, n.Y-start.Y)})
		}
	}
	if len(cands) == 0 {
		res.Reason = "На этаже QR-точки нет узлов графа"
		return res
	}
	sort.Slice(cands, func(x, y int) bool { return cands[x].d < cands[y].d })
	// Входами в граф считаются только узлы, сопоставимо близкие к ближайшему: иначе маршрут
	// «перепрыгнул» бы по прямой через заблокированный проход или стену.
	limit := cands[0].d*1.5 + 0.03*in.Span
	k := p.StartNodes
	if k < 1 {
		k = 1
	}
	n := 0
	for n < len(cands) && n < k && cands[n].d <= limit {
		n++
	}
	cands = cands[:n]

	const inf = math.MaxFloat64
	dist := make([]float64, len(in.Nodes))
	geo := make([]float64, len(in.Nodes))
	prev := make([]int, len(in.Nodes))
	prevEdge := make([]int64, len(in.Nodes))
	for i := range dist {
		dist[i], prev[i] = inf, -1
	}
	q := &queue{}
	for _, c := range cands {
		if p.critical(obs[in.Nodes[c.i].ID]) {
			continue
		}
		if c.d < dist[c.i] {
			dist[c.i], geo[c.i] = c.d, c.d
			heap.Push(q, item{c.i, c.d})
		}
	}
	for q.Len() > 0 {
		it := heap.Pop(q).(item)
		if it.dist > dist[it.node] {
			continue
		}
		for _, a := range adj[it.node] {
			nd := it.dist + a.w
			if nd < dist[a.to] {
				dist[a.to], geo[a.to] = nd, geo[it.node]+a.length
				prev[a.to], prevEdge[a.to] = it.node, a.edge
				heap.Push(q, item{a.to, nd})
			}
		}
	}

	best := -1
	hasExit := false
	for i, n := range in.Nodes {
		if n.Type != "exit" {
			continue
		}
		hasExit = true
		if dist[i] < inf && (best < 0 || dist[i] < dist[best]) {
			best = i
		}
	}
	switch {
	case !hasExit:
		res.Reason = "В здании не отмечено ни одного выхода"
		return res
	case best < 0:
		res.Reason = "Алгоритм не нашёл проходимого пути к выходам по имеющимся данным"
		return res
	}

	var rev []int64
	var redges []int64
	for cur := best; cur >= 0; cur = prev[cur] {
		rev = append(rev, in.Nodes[cur].ID)
		if prev[cur] >= 0 {
			redges = append(redges, prevEdge[cur])
		}
	}
	for i := len(rev) - 1; i >= 0; i-- {
		res.Path = append(res.Path, rev[i])
	}
	for i := len(redges) - 1; i >= 0; i-- {
		res.EdgeIDs = append(res.EdgeIDs, redges[i])
	}
	res.Found = true
	res.Cost = dist[best]
	res.Length = geo[best]
	res.Exit = in.Nodes[best].ID
	res.StartNode = res.Path[0]
	return res
}

// ---------- геометрия ----------

func orient(a, b, c [2]float64) float64 {
	return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0])
}

func onSegment(a, b, c [2]float64) bool {
	return math.Min(a[0], b[0]) <= c[0] && c[0] <= math.Max(a[0], b[0]) &&
		math.Min(a[1], b[1]) <= c[1] && c[1] <= math.Max(a[1], b[1])
}

func segmentsIntersect(p1, p2, p3, p4 [2]float64) bool {
	d1, d2 := orient(p3, p4, p1), orient(p3, p4, p2)
	d3, d4 := orient(p1, p2, p3), orient(p1, p2, p4)
	if ((d1 > 0 && d2 < 0) || (d1 < 0 && d2 > 0)) && ((d3 > 0 && d4 < 0) || (d3 < 0 && d4 > 0)) {
		return true
	}
	return (d1 == 0 && onSegment(p3, p4, p1)) || (d2 == 0 && onSegment(p3, p4, p2)) ||
		(d3 == 0 && onSegment(p1, p2, p3)) || (d4 == 0 && onSegment(p1, p2, p4))
}

func pointInPolygon(pt [2]float64, poly [][2]float64) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		if (poly[i][1] > pt[1]) != (poly[j][1] > pt[1]) &&
			pt[0] < (poly[j][0]-poly[i][0])*(pt[1]-poly[i][1])/(poly[j][1]-poly[i][1])+poly[i][0] {
			in = !in
		}
	}
	return in
}

func segmentHitsPolygon(a, b [2]float64, poly [][2]float64) bool {
	if len(poly) < 3 {
		return false
	}
	if pointInPolygon(a, poly) || pointInPolygon(b, poly) {
		return true
	}
	for i := range poly {
		if segmentsIntersect(a, b, poly[i], poly[(i+1)%len(poly)]) {
			return true
		}
	}
	return false
}
