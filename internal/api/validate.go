package api

import (
	"math"
	"strings"
	"unicode/utf8"
)

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// validDim — допустимый размер плана (единицы SVG).
func validDim(v float64) bool { return finite(v) && v > 0 && v <= 1e6 }

// validPoint проверяет, что точка лежит внутри плана w×h в координатах SVG.
func validPoint(x, y, w, h float64) bool {
	const eps = 1e-6
	return finite(x) && finite(y) && x >= 0 && y >= 0 && x <= w+eps && y <= h+eps
}

func tooLong(s string, max int) bool { return utf8.RuneCountInString(s) > max }

func clean(s string) string { return strings.TrimSpace(s) }
