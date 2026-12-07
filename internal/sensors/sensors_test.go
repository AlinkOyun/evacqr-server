package sensors

import "testing"

func f(v float64) *float64 { return &v }

func TestEvaluateByType(t *testing.T) {
	th := DefaultThresholds()
	cases := []struct {
		typ  string
		r    Reading
		want string
	}{
		{"smoke", Reading{Smoke: f(5)}, StateNormal},
		{"smoke", Reading{Smoke: f(20)}, StateWarning},
		{"smoke", Reading{Smoke: f(45)}, StateAlarm},
		{"smoke", Reading{Temperature: f(500)}, StateNormal}, // дымовой не реагирует на температуру
		{"heat", Reading{Temperature: f(44.9)}, StateNormal},
		{"heat", Reading{Temperature: f(45)}, StateWarning},
		{"heat", Reading{Temperature: f(57)}, StateAlarm},
		{"heat", Reading{Smoke: f(100)}, StateNormal},
		{"flame", Reading{Flame: f(0.3)}, StateWarning},
		{"flame", Reading{Flame: f(0.6)}, StateAlarm},
		{"co", Reading{Smoke: f(50)}, StateAlarm},
		{"combined", Reading{Temperature: f(20), Smoke: f(25), Flame: f(0)}, StateWarning},
		{"combined", Reading{Temperature: f(60), Smoke: f(0)}, StateAlarm},
		{"other", Reading{Flame: f(0.9)}, StateAlarm},
		{"smoke", Reading{}, StateNormal},
	}
	for _, c := range cases {
		if got := Evaluate(c.typ, c.r, th); got != c.want {
			t.Errorf("%s %+v: %s, ожидалось %s", c.typ, c.r, got, c.want)
		}
	}
}

func TestPrimary(t *testing.T) {
	r := Reading{Temperature: f(30), Smoke: f(10)}
	if v := Primary("smoke", r); v == nil || *v != 10 {
		t.Errorf("smoke: %v", v)
	}
	if v := Primary("heat", r); v == nil || *v != 30 {
		t.Errorf("heat: %v", v)
	}
	if v := Primary("flame", Reading{Temperature: f(30)}); v == nil || *v != 30 {
		t.Errorf("flame без пламени должен брать другую величину: %v", v)
	}
	if Primary("smoke", Reading{}) != nil {
		t.Error("пустое показание — nil")
	}
}

func TestValidate(t *testing.T) {
	if Validate(Reading{}) == "" {
		t.Error("пустое показание должно отклоняться")
	}
	if Validate(Reading{Smoke: f(50)}) != "" {
		t.Error("корректное показание отклонено")
	}
	for name, r := range map[string]Reading{
		"smoke>100": {Smoke: f(101)}, "smoke<0": {Smoke: f(-1)}, "flame>1": {Flame: f(1.1)},
		"temp<-60": {Temperature: f(-61)}, "temp>1500": {Temperature: f(1501)},
	} {
		if Validate(r) == "" {
			t.Errorf("%s: ожидалась ошибка", name)
		}
	}
}
