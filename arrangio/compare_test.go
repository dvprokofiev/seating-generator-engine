package arrangio

import (
	"testing"
	"time"

	"seating-generator/ga"
)

func buildSampleRequest() ga.Request {
	students := make([]ga.Student, 30)
	for i := range students {
		s := ga.Student{ID: i + 1, Name: "S"}
		switch {
		case i < 4:
			s.MedicalPreferredRows = []int{0}
		case i >= 4 && i < 8:
			s.PreferredRows = []int{0, 1}
		case i >= 8 && i < 12:
			s.PreferredColumns = []int{0, 1}
		case i >= 24:
			s.PreferredRows = []int{4}
		}
		students[i] = s
	}

	return ga.Request{
		Students:    students,
		ClassConfig: ga.ClassConfig{Rows: 5, Columns: 6},
		Preferences: [][]int{
			{1, 2}, {3, 4}, {5, 6}, {7, 8},
			{9, 10}, {10, 11}, {12, 13}, {14, 15},
			{16, 17}, {18, 19}, {20, 21}, {22, 23},
		},
		Forbidden: [][]int{
			{1, 15}, {2, 16}, {5, 20}, {6, 21},
			{9, 25}, {10, 26}, {14, 29}, {18, 30},
		},
		PriorityWeights: ga.PriorityWeights{
			Medical:     10,
			Preferences: 3,
			Friends:     6,
			Enemies:     8,
			Fill:        1,
		},
	}
}

func TestCompareGAAndArrangio(t *testing.T) {
	req := buildSampleRequest()

	tGA := time.Now()
	gaRes, gaFit, gaGens := ga.RunGA(req)
	gaDur := time.Since(tGA)

	tArr := time.Now()
	arrRes, arrFit, arrIters := Run(req, 25*time.Millisecond)
	arrDur := time.Since(tArr)

	if len(gaRes) != 30 {
		t.Fatalf("expected 30 GA seats, got %d", len(gaRes))
	}
	if len(arrRes) != 30 {
		t.Fatalf("expected 30 arrangio seats, got %d", len(arrRes))
	}

	seen := make(map[int]bool, 30)
	for _, r := range arrRes {
		if r.StudentID <= 0 {
			t.Fatalf("expected all 30 seats filled, got empty seat %+v", r)
		}
		if seen[r.StudentID] {
			t.Fatalf("duplicate student ID %d", r.StudentID)
		}
		seen[r.StudentID] = true
	}

	speedup := float64(gaDur) / float64(arrDur)
	t.Logf("GA       : %v | fitness=%.6f | gens=%d", gaDur.Round(time.Millisecond), gaFit, gaGens)
	t.Logf("Arrangio : %v | fitness=%.6f | iters=%d | speedup=%.1fx", arrDur.Round(time.Millisecond), arrFit, arrIters, speedup)
}
