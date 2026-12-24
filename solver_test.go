// Copyright (C) 2026 Прокофьев Даниил <d@dvprokofiev.ru>
// Лицензировано под GNU Affero General Public License v3.0
// Часть проекта генератора рассадок
package main

import (
	"testing"
	"time"

	"github.com/arrangio/core/geometry"
)

func buildSampleRequest(deskType string) Request {
	students := make([]Student, 20)
	for i := range students {
		s := Student{ID: i + 1, Name: "S"}
		switch {
		case i < 3:
			s.MedicalPreferredRows = []int{0}
		case i >= 3 && i < 6:
			s.PreferredRows = []int{0, 1}
		case i >= 6 && i < 9:
			s.PreferredColumns = []int{0, 1}
		}
		students[i] = s
	}
	return Request{
		Students:    students,
		ClassConfig: ClassConfig{Rows: 4, Columns: 6, DeskType: deskType},
		Preferences: [][]int{{1, 2}, {2, 1}, {4, 5}, {7, 8}},
		Forbidden:   [][]int{{1, 10}, {2, 11}, {4, 15}},
		PriorityWeights: PriorityWeights{
			Medical:     10,
			Preferences: 3,
			Friends:     6,
			Enemies:     8,
			Fill:        1,
		},
	}
}

func TestSolveSeatingEmptyStudents(t *testing.T) {
	req := Request{ClassConfig: ClassConfig{Rows: 2, Columns: 3}}
	seats, fit, iters, err := solveSeating(req, solveConfig{Budget: 10 * time.Millisecond, Seed: 1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(seats) != 6 || fit != 0 || iters != 0 {
		t.Fatalf("unexpected empty result: len=%d fit=%v iters=%d", len(seats), fit, iters)
	}
	for _, s := range seats {
		if s.Student != "-" || s.StudentID != -1 {
			t.Fatalf("expected empty seat marker, got %+v", s)
		}
	}
}

func TestSolveSeatingDeterminism(t *testing.T) {
	req := buildSampleRequest(deskDouble)
	cfg := solveConfig{MaxIterations: 500, Seed: 12345}

	r1, f1, it1, err := solveSeating(req, cfg)
	if err != nil {
		t.Fatalf("first solve failed: %v", err)
	}
	r2, f2, it2, err := solveSeating(req, cfg)
	if err != nil {
		t.Fatalf("second solve failed: %v", err)
	}
	if len(r1) != len(r2) || it1 != it2 || f1 != f2 {
		t.Fatalf("non-deterministic summary: len=%d/%d iters=%d/%d fit=%v/%v", len(r1), len(r2), it1, it2, f1, f2)
	}
	for i := range r1 {
		if r1[i].StudentID != r2[i].StudentID {
			t.Fatalf("non-deterministic seating at seat %d: %d vs %d", i, r1[i].StudentID, r2[i].StudentID)
		}
	}
}

func TestSolveSeatingCompletenessAndConstraints(t *testing.T) {
	req := buildSampleRequest(deskDouble)
	seats, fit, _, err := solveSeating(req, solveConfig{Budget: 30 * time.Millisecond, Seed: 7})
	if err != nil {
		t.Fatalf("solve failed: %v", err)
	}
	if len(seats) != 24 {
		t.Fatalf("expected 24 seats, got %d", len(seats))
	}
	if fit < 0 || fit > 1 {
		t.Fatalf("expected fitness in [0,1], got %v", fit)
	}
	seen := make(map[int]bool, len(req.Students))
	for _, s := range seats {
		if s.StudentID == -1 {
			continue
		}
		if seen[s.StudentID] {
			t.Fatalf("duplicate student ID %d", s.StudentID)
		}
		seen[s.StudentID] = true
	}
	if len(seen) != len(req.Students) {
		t.Fatalf("expected %d placed students, got %d", len(req.Students), len(seen))
	}
}

func TestSolveSeatingSingleVsDoubleGeometry(t *testing.T) {
	m := geometry.L1Metric{}
	if d := m.Distance(slotAnchor(0, 0, deskDouble), slotAnchor(0, 1, deskDouble)); d != 1 {
		t.Fatalf("expected double-desk distance 1, got %v", d)
	}
	if d := m.Distance(slotAnchor(0, 1, deskDouble), slotAnchor(0, 2, deskDouble)); d != 2 {
		t.Fatalf("expected double-desk aisle distance 2, got %v", d)
	}
	if d := m.Distance(slotAnchor(0, 0, deskSingle), slotAnchor(0, 1, deskSingle)); d != 2 {
		t.Fatalf("expected single-desk neighbor distance 2, got %v", d)
	}

	// adjacent friends on single desks (distance 2) must receive full friend satisfaction 1.0
	pairReq := Request{
		ClassConfig:     ClassConfig{Rows: 1, Columns: 2, DeskType: deskSingle},
		Students:        []Student{{ID: 1, Name: "A"}, {ID: 2, Name: "B"}},
		PriorityWeights: PriorityWeights{Friends: 6},
	}
	pairSeats, _ := evaluateSolution(pairReq, deskSingle, []int{0, 1}, []studentPair{{u: 0, v: 1}}, nil)
	if pairSeats[0].Satisfaction.Friends != 1.0 {
		t.Fatalf("expected adjacent single-desk friends score 1.0, got %v", pairSeats[0].Satisfaction.Friends)
	}

	req := buildSampleRequest(deskSingle)
	seats, _, _, err := solveSeating(req, solveConfig{Budget: 25 * time.Millisecond, Seed: 9})
	if err != nil {
		t.Fatalf("single-desk solve failed: %v", err)
	}
	placed := 0
	for _, s := range seats {
		if s.StudentID > 0 {
			placed++
		}
	}
	if placed != len(req.Students) {
		t.Fatalf("expected %d placed students for single desks, got %d", len(req.Students), placed)
	}
}

func TestEvaluateSolutionComplaints(t *testing.T) {
	req := Request{
		ClassConfig: ClassConfig{Rows: 3, Columns: 2, DeskType: deskDouble},
		Students: []Student{
			{ID: 1, Name: "MedStudent", MedicalPreferredRows: []int{0}},
			{ID: 2, Name: "Enemy"},
			{ID: 3, Name: "Plain"},
		},
		PriorityWeights: PriorityWeights{Medical: 10, Enemies: 8, Fill: 1},
	}
	enemies := []studentPair{{u: 0, v: 1}}

	// MedStudent at row 2 col 0 (violates row 0) beside Enemy at row 2 col 1 (dist 1 < 4)
	badSeats, _ := evaluateSolution(req, deskDouble, []int{4, 5, 3}, nil, enemies)
	if len(badSeats[4].Satisfaction.Complaints) != 2 {
		t.Fatalf("expected 2 complaints (medical + enemy), got %v", badSeats[4].Satisfaction.Complaints)
	}

	// MedStudent at row 0 col 0 (ok), Enemy at row 2 col 1 (dist 5 >= 4), Plain at row 1 col 0
	goodSeats, _ := evaluateSolution(req, deskDouble, []int{0, 5, 2}, nil, enemies)
	if len(goodSeats[0].Satisfaction.Complaints) != 0 {
		t.Fatalf("expected no complaints for satisfied medical student, got %v", goodSeats[0].Satisfaction.Complaints)
	}
	if len(goodSeats[2].Satisfaction.Complaints) != 0 {
		t.Fatalf("expected no complaints for plain student, got %v", goodSeats[2].Satisfaction.Complaints)
	}
}
