package collector

import (
	"math"
	"testing"
)

func TestParseStatState(t *testing.T) {
	tests := []struct {
		stat string
		want byte
		ok   bool
	}{
		{"1234 (python) R 1 1234 1234 0 -1", 'R', true},
		{"1234 (my (odd) name) D 1 1234", 'D', true},
		{"1234 (a) b) S 1", 'S', true},
		{"1234 (truncated", 0, false},
		{"1234 (x)", 0, false},
	}
	for _, tt := range tests {
		got, ok := parseStatState([]byte(tt.stat))
		if got != tt.want || ok != tt.ok {
			t.Errorf("parseStatState(%q) = %q, %v; want %q, %v", tt.stat, got, ok, tt.want, tt.ok)
		}
	}
}

func TestUpdateUserLoad(t *testing.T) {
	userLoadCache.Lock()
	userLoadCache.byUID = make(map[string][3]float64)
	userLoadCache.Unlock()

	// A constant 4 active threads for 15 minutes converges like the kernel.
	for range 180 {
		updateUserLoad(map[string]int{"1000": 4})
	}
	avg := userLoadCache.byUID["1000"]
	if math.Abs(avg[0]-4) > 0.01 {
		t.Errorf("load_1 = %v, want ~4", avg[0])
	}
	if want := 4 * (1 - math.Exp(-1)); math.Abs(avg[2]-want) > 0.01 {
		t.Errorf("load_15 = %v, want ~%v", avg[2], want)
	}

	// Once idle, the uid decays and is eventually dropped.
	for range 2000 {
		updateUserLoad(map[string]int{})
	}
	if _, ok := userLoadCache.byUID["1000"]; ok {
		t.Errorf("idle uid still present: %v", userLoadCache.byUID["1000"])
	}
}
