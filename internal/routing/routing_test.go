package routing

import (
	"math"
	"testing"
)

func fp(v float64) *float64 { return &v }

// Тестовое здание, этаж 1 (координаты):
//
//	S(0,0) --- B(100,0) --- X(200,0) [выход]
//	  \                      /
//	   C(100,100) -----------        (обходной путь длиннее)
func baseInput() Input {
	return Input{
		Span: 300,
		Nodes: []Node{
			{ID: 1, FloorID: 1, Level: 1, X: 0, Y: 0, Type: "junction", Name: "S"},
			{ID: 2, FloorID: 1, Level: 1, X: 100, Y: 0, Type: "junction", Name: "B"},
			{ID: 3, FloorID: 1, Level: 1, X: 200, Y: 0, Type: "exit", Name: "X"},
			{ID: 4, FloorID: 1, Level: 1, X: 100, Y: 100, Type: "junction", Name: "C"},
		},
		Edges: []Edge{
			{ID: 10, A: 1, B: 2, Length: 100, Width: 1.5},
			{ID: 11, A: 2, B: 3, Length: 100, Width: 1.5},
			{ID: 12, A: 1, B: 4, Length: 141.4, Width: 1.5},
			{ID: 13, A: 4, B: 3, Length: 141.4, Width: 1.5},
		},
	}
}

func route(in Input) Result { return Route(in, Point{FloorID: 1, X: 0, Y: 0}, DefaultParams()) }

func TestShortestPathWithoutHazards(t *testing.T) {
	r := route(baseInput())
	if !r.Found {
		t.Fatal(r.Reason)
	}
	want := []int64{1, 2, 3}
	if len(r.Path) != 3 || r.Path[0] != want[0] || r.Path[1] != want[1] || r.Path[2] != want[2] {
		t.Errorf("путь %v, ожидалось %v", r.Path, want)
	}
	if math.Abs(r.Cost-200) > 1e-6 || math.Abs(r.Length-200) > 1e-6 || r.Exit != 3 {
		t.Errorf("стоимость %v длина %v выход %v", r.Cost, r.Length, r.Exit)
	}
}

func TestSmokeDetourAndCriticalExclusion(t *testing.T) {
	in := baseInput()
	// умеренное задымление у B: путь дорожает, но остаётся короче обхода? Проверяем рост стоимости
	in.Sensors = []SensorObs{{FloorID: 1, X: 100, Y: 0, Radius: 30, State: "warning", Smoke: fp(30)}}
	r := route(in)
	if !r.Found || r.Cost <= 200 || r.Penalized == 0 {
		t.Errorf("умеренный дым должен удорожать путь: %+v", r)
	}

	// сильный дым: путь через B дороже обхода → маршрут меняется
	in.Sensors[0].Smoke = fp(75)
	r = route(in)
	if !r.Found || r.Path[1] != 4 {
		t.Errorf("при сильном дыме ожидался обход через C: %+v", r)
	}

	// критический дым исключает проходы у B
	in.Sensors[0].Smoke = fp(90)
	r = route(in)
	if !r.Found || r.Path[1] != 4 || r.Excluded == 0 {
		t.Errorf("критический дым исключает проходы: %+v", r)
	}
}

func TestNoRouteWhenEverythingBlocked(t *testing.T) {
	in := baseInput()
	in.Edges[1].Blocked = true // B—X
	in.Edges[3].Blocked = true // C—X
	r := route(in)
	if r.Found || r.Reason == "" {
		t.Errorf("маршрута быть не должно, причина обязана быть указана: %+v", r)
	}
}

func TestBlockedEdgeIsAvoided(t *testing.T) {
	in := baseInput()
	in.Edges[0].Blocked = true // S—B
	r := route(in)
	if !r.Found || r.Path[1] != 4 {
		t.Errorf("ожидался обход: %+v", r)
	}
}

func TestFireAtExitMakesItUnreachable(t *testing.T) {
	in := baseInput()
	in.Sensors = []SensorObs{{FloorID: 1, X: 200, Y: 0, Radius: 20, State: "alarm", Flame: fp(0.9), Temp: fp(300)}}
	r := route(in)
	if r.Found {
		t.Errorf("единственный выход горит: %+v", r)
	}
}

func TestStartingInsideCriticalZoneIsNotUsed(t *testing.T) {
	in := baseInput()
	in.Sensors = []SensorObs{{FloorID: 1, X: 0, Y: 0, Radius: 10, State: "alarm", Smoke: fp(95)}}
	if r := route(in); r.Found {
		t.Errorf("все ближайшие входы в граф критичны: %+v", r)
	}
}

func TestCongestionAndWidthPenalties(t *testing.T) {
	in := baseInput()
	in.Edges[0].Congested = true
	in.Edges[1].Congested = true
	// путь через B: 2×(100+75) = 350 > обход 282.8 → выбирается C
	if r := route(in); !r.Found || r.Path[1] != 4 {
		t.Errorf("скопление людей должно уводить маршрут: %+v", r)
	}

	in = baseInput()
	for i := range in.Edges[:2] {
		in.Edges[i].Width = 0.6 // узкий проход: +100% к весу
	}
	if r := route(in); !r.Found || r.Path[1] != 4 {
		t.Errorf("узкий проход должен удорожать путь: %+v", r)
	}
	// узость без альтернативы — маршрут всё равно есть (это надбавка, не запрет)
	in.Edges[2].Blocked = true
	if r := route(in); !r.Found || r.Path[1] != 2 {
		t.Errorf("узкий проход не должен исключаться: %+v", r)
	}
}

func TestHazardZoneTrust(t *testing.T) {
	square := [][2]float64{{80, -20}, {120, -20}, {120, 20}, {80, 20}} // накрывает узел B
	mk := func(src string, level int) Input {
		in := baseInput()
		in.Hazards = []Hazard{{FloorID: 1, Points: square, Level: level, Source: src}}
		return in
	}
	// Единичное сообщение посетителя (доверие 0.2) не исключает проходы даже на уровне 4.
	r := route(mk("visitor", 4))
	if !r.Found || r.Excluded != 0 {
		t.Errorf("сообщение посетителя не должно исключать проходы: %+v", r)
	}
	// Зона администратора уровня 4 исключает проходы через неё.
	r = route(mk("admin", 4))
	if !r.Found || r.Path[1] != 4 || r.Excluded == 0 {
		t.Errorf("подтверждённая зона 4 уровня исключает проходы: %+v", r)
	}
	// Зона низкого уровня только удорожает.
	r = route(mk("admin", 1))
	if !r.Found || r.Excluded != 0 || r.Cost <= 200 {
		t.Errorf("зона 1 уровня — надбавка к весу: %+v", r)
	}
}

func TestTrustOrdering(t *testing.T) {
	if !(Trust("firefighter") >= Trust("sensor") && Trust("sensor") > Trust("camera") && Trust("camera") > Trust("visitor")) {
		t.Error("порядок доверия нарушен")
	}
	if Trust("неизвестный") <= 0 || Trust("неизвестный") >= minTrustToExclude {
		t.Error("неизвестный источник не должен иметь права исключать проходы")
	}
}

func TestMultiFloorRouteViaStairs(t *testing.T) {
	in := Input{
		Span: 300,
		Nodes: []Node{
			{ID: 1, FloorID: 2, Level: 2, X: 0, Y: 0, Type: "junction"},
			{ID: 2, FloorID: 2, Level: 2, X: 100, Y: 0, Type: "stairs"},
			{ID: 3, FloorID: 1, Level: 1, X: 100, Y: 0, Type: "stairs"},
			{ID: 4, FloorID: 1, Level: 1, X: 200, Y: 0, Type: "exit"},
		},
		Edges: []Edge{
			{ID: 1, A: 1, B: 2, Length: 100, Width: 1.5},
			{ID: 2, A: 2, B: 3, Length: 12, Width: 1.5}, // переход
			{ID: 3, A: 3, B: 4, Length: 100, Width: 1.5},
		},
	}
	r := Route(in, Point{FloorID: 2, X: 5, Y: 0}, DefaultParams())
	if !r.Found || len(r.Path) != 4 || r.Exit != 4 {
		t.Fatalf("%+v", r)
	}
	if math.Abs(r.Length-(5+100+12+100)) > 1e-6 {
		t.Errorf("длина %v", r.Length)
	}
	// блокировка перехода — маршрута нет
	in.Edges[1].Blocked = true
	if r := Route(in, Point{FloorID: 2, X: 5, Y: 0}, DefaultParams()); r.Found {
		t.Error("переход заблокирован — маршрута быть не должно")
	}
}

func TestStartSnapsToNearestNodeAndReasons(t *testing.T) {
	in := baseInput()
	r := Route(in, Point{FloorID: 1, X: 190, Y: 10}, DefaultParams())
	if !r.Found || r.StartNode != 3 {
		t.Errorf("старт у выхода должен привязаться к его узлу: %+v", r)
	}
	if r := Route(in, Point{FloorID: 9, X: 0, Y: 0}, DefaultParams()); r.Found || r.Reason == "" {
		t.Error("на этаже без узлов — причина обязательна")
	}
	in.Nodes[2].Type = "junction"
	if r := route(in); r.Found || r.Reason == "" {
		t.Error("без выходов — причина обязательна")
	}
}

func TestObserveUsesSensorInfluenceAndFaults(t *testing.T) {
	in := baseInput()
	in.Sensors = []SensorObs{
		{FloorID: 1, X: 100, Y: 0, Radius: 10, State: "alarm", Smoke: fp(50), Temp: fp(70)},
		{FloorID: 2, X: 100, Y: 0, Radius: 500, State: "alarm", Smoke: fp(99)},                 // другой этаж
		{FloorID: 1, X: 100, Y: 100, Radius: 10, State: "fault"},                                  // неисправный
		{FloorID: 1, X: 0, Y: 0, Radius: 5, State: "warning"},                                    // без показаний
	}
	o := Observe(in, DefaultParams())
	if o[2].Smoke != 50 || o[2].Temp != 70 || !o[2].Alarm {
		t.Errorf("узел B: %+v", o[2])
	}
	if !o[4].Fault || o[4].Smoke != 0 {
		t.Errorf("узел C: %+v", o[4])
	}
	if o[1].Smoke != 25 {
		t.Errorf("оценка по состоянию без показаний: %+v", o[1])
	}
	if o[3].Smoke != 0 {
		t.Errorf("влияние датчика не должно выходить за его зону: %+v", o[3])
	}
}

func TestGeometry(t *testing.T) {
	sq := [][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}}
	if !pointInPolygon([2]float64{5, 5}, sq) || pointInPolygon([2]float64{15, 5}, sq) {
		t.Error("pointInPolygon")
	}
	if !segmentHitsPolygon([2]float64{-5, 5}, [2]float64{15, 5}, sq) {
		t.Error("отрезок пересекает квадрат насквозь")
	}
	if !segmentHitsPolygon([2]float64{2, 2}, [2]float64{3, 3}, sq) {
		t.Error("отрезок внутри квадрата")
	}
	if segmentHitsPolygon([2]float64{-5, 20}, [2]float64{15, 20}, sq) {
		t.Error("отрезок мимо квадрата")
	}
	if segmentHitsPolygon([2]float64{0, 0}, [2]float64{1, 1}, [][2]float64{{0, 0}, {1, 1}}) {
		t.Error("вырожденный многоугольник игнорируется")
	}
}
