// Package sensors: приём показаний датчиков и вычисление их состояния по порогам.
// Через этот пакет проходят и показания реальных устройств, и показания симулятора.
package sensors

import (
	"context"
	"errors"
	"fmt"
	"math"

	"qrevac/internal/repositories"
)

// Reading — показание датчика. Отсутствующие величины — nil.
// Единицы: температура °C; задымление 0…100 (условная шкала); пламя 0…1 (условный показатель).
type Reading struct {
	Temperature *float64
	Smoke       *float64
	Flame       *float64
}

type Thresholds struct {
	TempWarn, TempAlarm   float64
	SmokeWarn, SmokeAlarm float64
	FlameWarn, FlameAlarm float64
}

// DefaultThresholds — условные пороги демонстрационной системы, а не параметры сертифицированного оборудования.
func DefaultThresholds() Thresholds {
	return Thresholds{TempWarn: 45, TempAlarm: 57, SmokeWarn: 20, SmokeAlarm: 45, FlameWarn: 0.3, FlameAlarm: 0.6}
}

const (
	StateNormal  = "normal"
	StateWarning = "warning"
	StateAlarm   = "alarm"
)

func level(v *float64, warn, alarm float64) int {
	switch {
	case v == nil:
		return 0
	case *v >= alarm:
		return 2
	case *v >= warn:
		return 1
	}
	return 0
}

// Evaluate возвращает состояние датчика по его типу и показанию.
// Какие величины учитываются, зависит от типа: дымовой и CO — задымление, тепловой — температура,
// пламени — пламя, комбинированный и прочие — всё.
func Evaluate(sensorType string, r Reading, th Thresholds) string {
	t := level(r.Temperature, th.TempWarn, th.TempAlarm)
	s := level(r.Smoke, th.SmokeWarn, th.SmokeAlarm)
	f := level(r.Flame, th.FlameWarn, th.FlameAlarm)
	var lv int
	switch sensorType {
	case "smoke", "co":
		lv = s
	case "heat":
		lv = t
	case "flame":
		lv = f
	default:
		lv = max(t, s, f)
	}
	return [...]string{StateNormal, StateWarning, StateAlarm}[lv]
}

// Primary — основная величина датчика для карточки (по типу датчика).
func Primary(sensorType string, r Reading) *float64 {
	pick := func(vs ...*float64) *float64 {
		for _, v := range vs {
			if v != nil {
				return v
			}
		}
		return nil
	}
	switch sensorType {
	case "heat":
		return pick(r.Temperature, r.Smoke, r.Flame)
	case "flame":
		return pick(r.Flame, r.Smoke, r.Temperature)
	default:
		return pick(r.Smoke, r.Temperature, r.Flame)
	}
}

// Validate проверяет допустимость показания; возвращает текст ошибки или пустую строку.
func Validate(r Reading) string {
	if r.Temperature == nil && r.Smoke == nil && r.Flame == nil {
		return "Передайте хотя бы одну величину: temperature, smoke или flame"
	}
	chk := func(v *float64, lo, hi float64, name string) string {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0) || *v < lo || *v > hi) {
			return fmt.Sprintf("%s должно быть в диапазоне %g…%g", name, lo, hi)
		}
		return ""
	}
	for _, m := range []string{
		chk(r.Temperature, -60, 1500, "temperature"),
		chk(r.Smoke, 0, 100, "smoke"),
		chk(r.Flame, 0, 1, "flame"),
	} {
		if m != "" {
			return m
		}
	}
	return ""
}

type Service struct {
	repo *repositories.Repo
	th   Thresholds
}

func NewService(repo *repositories.Repo) *Service {
	return &Service{repo: repo, th: DefaultThresholds()}
}

// Ingest принимает показание: вычисляет состояние, сохраняет и возвращает прежнее и новое состояние.
func (s *Service) Ingest(ctx context.Context, sensorID int64, r Reading, source string) (oldState, newState string, err error) {
	if msg := Validate(r); msg != "" {
		return "", "", errors.New(msg)
	}
	sensor, err := s.repo.GetSensor(ctx, sensorID)
	if err != nil {
		return "", "", err
	}
	newState = Evaluate(sensor.Type, r, s.th)
	oldState, err = s.repo.RecordReading(ctx, sensorID, r.Temperature, r.Smoke, r.Flame, Primary(sensor.Type, r), newState, source)
	return oldState, newState, err
}

// SetFault сообщает о неисправности датчика (fault=true) либо о восстановлении связи.
func (s *Service) SetFault(ctx context.Context, sensorID int64, fault bool) error {
	_, err := s.repo.SetSensorFault(ctx, sensorID, fault)
	return err
}
