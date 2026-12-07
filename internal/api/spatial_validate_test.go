package api

import (
	"math"
	"strings"
	"testing"

	"qrevac/internal/models"
)

func fp(v float64) *float64 { return &v }
func sp(v string) *string   { return &v }

func TestSensorDefaultsAndBounds(t *testing.T) {
	in := &objectInput{X: 100, Y: 50}
	v, msg := in.sensor(1000, 500)
	if msg != "" {
		t.Fatal(msg)
	}
	if v.Type != "smoke" || v.State != "normal" || v.Radius != 40 {
		t.Errorf("значения по умолчанию: %+v", v)
	}
	for name, bad := range map[string]*objectInput{
		"вне плана":      {X: 1001, Y: 5},
		"тип":            {X: 1, Y: 1, Type: "laser"},
		"состояние":      {X: 1, Y: 1, State: "boom"},
		"радиус":         {X: 1, Y: 1, Radius: fp(-1)},
		"радиус огромный": {X: 1, Y: 1, Radius: fp(5000)},
		"устройство":     {X: 1, Y: 1, DeviceID: sp("bad id!")},
		"имя":            {X: 1, Y: 1, Name: strings.Repeat("я", 101)},
	} {
		if _, msg := bad.sensor(1000, 500); msg == "" {
			t.Errorf("%s: ожидалась ошибка", name)
		}
	}
}

func TestDeviceIDNormalization(t *testing.T) {
	v, msg := normDevice(sp("  SENS-01  "))
	if msg != "" || v == nil || *v != "SENS-01" {
		t.Fatalf("получено %v %q", v, msg)
	}
	if v, msg := normDevice(sp("   ")); v != nil || msg != "" {
		t.Error("пустой идентификатор должен превращаться в nil")
	}
}

func TestCameraValidation(t *testing.T) {
	if _, msg := (&objectInput{X: 1, Y: 1, Direction: 359.9}).camera(10, 10); msg != "" {
		t.Error(msg)
	}
	for name, in := range map[string]*objectInput{
		"направление 360": {X: 1, Y: 1, Direction: 360},
		"направление <0":  {X: 1, Y: 1, Direction: -1},
		"угол 0":          {X: 1, Y: 1, FOV: fp(0)},
		"угол 400":        {X: 1, Y: 1, FOV: fp(400)},
		"статус":          {X: 1, Y: 1, Status: "x"},
	} {
		if _, msg := in.camera(10, 10); msg == "" {
			t.Errorf("%s: ожидалась ошибка", name)
		}
	}
	if v, _ := (&objectInput{X: 1, Y: 1}).camera(10, 10); v.FOV != 90 {
		t.Errorf("угол по умолчанию %v", v.FOV)
	}
}

func TestEdgeParams(t *testing.T) {
	a := models.NavNode{ID: 1, FloorID: 1, X: 0, Y: 0, Type: "junction"}
	b := models.NavNode{ID: 2, FloorID: 1, X: 3, Y: 4, Type: "junction"}

	l, w, base, st, msg := edgeParams(&objectInput{Length: fp(999)}, a, b, nil)
	if msg != "" || math.Abs(l-5) > 1e-9 || base != l || w != 1.2 || st != "open" {
		t.Errorf("внутри этажа длина считается по узлам: %v %v %v %v %q", l, w, base, st, msg)
	}

	// совпадающие узлы не дают нулевую длину
	if l, _, _, _, msg := edgeParams(&objectInput{}, a, a, nil); msg != "" || l <= 0 {
		t.Errorf("нулевая длина: %v %q", l, msg)
	}

	// переход между этажами: длина по умолчанию и ручная
	c := models.NavNode{ID: 3, FloorID: 2, X: 900, Y: 900, Type: "stairs"}
	if l, _, _, _, msg := edgeParams(&objectInput{}, a, c, nil); msg != "" || l != defaultTransitionLength {
		t.Errorf("длина перехода по умолчанию: %v %q", l, msg)
	}
	if l, _, _, _, _ := edgeParams(&objectInput{Length: fp(12)}, a, c, nil); l != 12 {
		t.Errorf("ручная длина перехода: %v", l)
	}

	// при обновлении базовый вес сохраняется, если не передан
	cur := &models.NavEdge{Length: 5, Width: 2, BaseWeight: 7, State: "congested"}
	l, w, base, st, msg = edgeParams(&objectInput{}, a, b, cur)
	if msg != "" || base != 7 || w != 2 || st != "congested" {
		t.Errorf("обновление: %v %v %v %v %q", l, w, base, st, msg)
	}

	for name, in := range map[string]*objectInput{
		"состояние": {State: "closed"}, "ширина 0": {Width: fp(0)}, "ширина 100": {Width: fp(100)}, "вес <0": {BaseWeight: fp(-1)},
	} {
		if _, _, _, _, msg := edgeParams(in, a, b, nil); msg == "" {
			t.Errorf("%s: ожидалась ошибка", name)
		}
	}
}

func TestHazardValidation(t *testing.T) {
	ok := &objectInput{HazardType: "fire", Level: 3, Points: [][2]float64{{0, 0}, {10, 0}, {5, 8}}}
	v, msg := ok.hazard(100, 100)
	if msg != "" || v.Source != "admin" || v.Geometry.Type != "polygon" {
		t.Fatalf("%+v %q", v, msg)
	}
	for name, in := range map[string]*objectInput{
		"две вершины": {HazardType: "fire", Level: 1, Points: [][2]float64{{0, 0}, {1, 1}}},
		"вне плана":   {HazardType: "fire", Level: 1, Points: [][2]float64{{0, 0}, {1, 1}, {101, 5}}},
		"уровень 5":   {HazardType: "fire", Level: 5, Points: ok.Points},
		"тип":         {HazardType: "x", Level: 1, Points: ok.Points},
		"источник":    {HazardType: "fire", Level: 1, Source: "rumor", Points: ok.Points},
	} {
		if _, msg := in.hazard(100, 100); msg == "" {
			t.Errorf("%s: ожидалась ошибка", name)
		}
	}
}
