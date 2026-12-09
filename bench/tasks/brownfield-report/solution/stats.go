// Package stats summarizes a list of measurements.
package stats

import (
	"sort"
	"strconv"
	"strings"
)

// Summary describes a list of measurements.
type Summary struct {
	Count  int
	Min    float64
	Max    float64
	Mean   float64
	Median float64
}

// Summarize describes xs without changing it. The zero Summary describes an
// empty list.
func Summarize(xs []float64) Summary {
	if len(xs) == 0 {
		return Summary{}
	}
	s := Summary{Count: len(xs), Min: xs[0], Max: xs[0]}
	sum := 0.0
	for _, x := range xs {
		if x < s.Min {
			s.Min = x
		}
		if x > s.Max {
			s.Max = x
		}
		sum += x
	}
	s.Mean = sum / float64(len(xs))
	sorted := append([]float64(nil), xs...)
	sort.Float64s(sorted)
	if n := len(sorted); n%2 == 1 {
		s.Median = sorted[n/2]
	} else {
		s.Median = (sorted[n/2-1] + sorted[n/2]) / 2
	}
	return s
}

func num(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }

// String formats s on one line, as shown in README.md.
func (s Summary) String() string {
	if s.Count == 0 {
		return "count=0"
	}
	parts := []string{
		"count=" + strconv.Itoa(s.Count),
		"min=" + num(s.Min),
		"max=" + num(s.Max),
		"mean=" + num(s.Mean),
		"median=" + num(s.Median),
	}
	return strings.Join(parts, " ")
}
