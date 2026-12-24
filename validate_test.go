// Copyright (C) 2026 Прокофьев Даниил <d@dvprokofiev.ru>
// Лицензировано под GNU Affero General Public License v3.0
// Часть проекта генератора рассадок
package main

import (
	"math"
	"seating-generator/ga"
	"strings"
	"testing"
)

func makeStudents(n int) []ga.Student {
	students := make([]ga.Student, n)
	for i := range students {
		students[i] = ga.Student{ID: i + 1, Name: "S"}
	}
	return students
}

func TestValidateRequest(t *testing.T) {
	tests := []struct {
		name    string
		req     ga.Request
		wantErr string
	}{
		{
			name: "valid normal request",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 6},
				Students:    makeStudents(3),
				Preferences: [][]int{{1, 2}},
				Forbidden:   [][]int{{2, 3}},
				PriorityWeights: ga.PriorityWeights{
					Medical:     10,
					Preferences: 3,
					Friends:     6,
					Enemies:     8,
					Fill:        1,
				},
			},
		},
		{
			name: "valid empty students",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 6},
			},
		},
		{
			name: "valid elongated room with 200 seats",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 40, Columns: 5},
			},
		},
		{
			name: "valid minimum room 1x1",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 1, Columns: 1},
			},
		},
		{
			name: "valid max columns 5x40",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 40},
			},
		},
		{
			name: "valid max 80 students",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 10, Columns: 10},
				Students:    makeStudents(80),
			},
		},
		{
			name: "valid full room students equal seats",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 2, Columns: 2},
				Students:    makeStudents(4),
			},
		},
		{
			name: "rows zero",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 0, Columns: 6},
			},
			wantErr: "rows must be between",
		},
		{
			name: "rows negative",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: -5, Columns: 6},
			},
			wantErr: "rows must be between",
		},
		{
			name: "rows over limit",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 41, Columns: 1},
			},
			wantErr: "rows must be between",
		},
		{
			name: "columns zero",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 0},
			},
			wantErr: "columns must be between",
		},
		{
			name: "columns negative",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: -5},
			},
			wantErr: "columns must be between",
		},
		{
			name: "columns over limit",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 1, Columns: 41},
			},
			wantErr: "columns must be between",
		},
		{
			name: "both dimensions negative",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: -10, Columns: -10},
			},
			wantErr: "rows must be between",
		},
		{
			name: "seats over limit 40x40",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 40, Columns: 40},
			},
			wantErr: "more than 200 seats",
		},
		{
			name: "seats over limit 15x15",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 15, Columns: 15},
			},
			wantErr: "more than 200 seats",
		},
		{
			name: "students over 80",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 10, Columns: 10},
				Students:    makeStudents(81),
			},
			wantErr: "too many students",
		},
		{
			name: "students exceed seats",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 2, Columns: 2},
				Students:    makeStudents(5),
			},
			wantErr: "classroom is too small",
		},
		{
			name: "duplicate student ID",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 6},
				Students: []ga.Student{
					{ID: 1, Name: "A"},
					{ID: 2, Name: "B"},
					{ID: 1, Name: "C"},
				},
			},
			wantErr: "duplicate student ID",
		},
		{
			name: "negative weight",
			req: ga.Request{
				ClassConfig:     ga.ClassConfig{Rows: 5, Columns: 6},
				PriorityWeights: ga.PriorityWeights{Medical: -1},
			},
			wantErr: "invalid priority weight medical",
		},
		{
			name: "NaN weight",
			req: ga.Request{
				ClassConfig:     ga.ClassConfig{Rows: 5, Columns: 6},
				PriorityWeights: ga.PriorityWeights{Preferences: math.NaN()},
			},
			wantErr: "invalid priority weight preferences",
		},
		{
			name: "positive Inf weight",
			req: ga.Request{
				ClassConfig:     ga.ClassConfig{Rows: 5, Columns: 6},
				PriorityWeights: ga.PriorityWeights{Friends: math.Inf(1)},
			},
			wantErr: "invalid priority weight friends",
		},
		{
			name: "negative Inf weight",
			req: ga.Request{
				ClassConfig:     ga.ClassConfig{Rows: 5, Columns: 6},
				PriorityWeights: ga.PriorityWeights{Enemies: math.Inf(-1)},
			},
			wantErr: "invalid priority weight enemies",
		},
		{
			name: "negative fill weight",
			req: ga.Request{
				ClassConfig:     ga.ClassConfig{Rows: 5, Columns: 6},
				PriorityWeights: ga.PriorityWeights{Fill: -0.1},
			},
			wantErr: "invalid priority weight fill",
		},
		{
			name: "preferences empty pair",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 6},
				Preferences: [][]int{{}},
			},
			wantErr: "invalid preferences pair at index 0: must contain exactly 2 student IDs",
		},
		{
			name: "preferences single element pair",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 6},
				Preferences: [][]int{{1}},
			},
			wantErr: "invalid preferences pair at index 0: must contain exactly 2 student IDs",
		},
		{
			name: "preferences three element pair",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 6},
				Preferences: [][]int{{1, 2, 3}},
			},
			wantErr: "invalid preferences pair at index 0: must contain exactly 2 student IDs",
		},
		{
			name: "preferences self loop",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 6},
				Preferences: [][]int{{1, 1}},
			},
			wantErr: "invalid preferences pair at index 0: student cannot be paired with self",
		},
		{
			name: "forbidden empty pair",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 6},
				Forbidden:   [][]int{{}},
			},
			wantErr: "invalid forbidden pair at index 0: must contain exactly 2 student IDs",
		},
		{
			name: "forbidden single element pair",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 6},
				Forbidden:   [][]int{{2}},
			},
			wantErr: "invalid forbidden pair at index 0: must contain exactly 2 student IDs",
		},
		{
			name: "forbidden self loop",
			req: ga.Request{
				ClassConfig: ga.ClassConfig{Rows: 5, Columns: 6},
				Forbidden:   [][]int{{2, 2}},
			},
			wantErr: "invalid forbidden pair at index 0: student cannot be paired with self",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateRequest(tc.req)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q for %q, got nil", tc.wantErr, tc.name)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected error containing %q for %q, got %q", tc.wantErr, tc.name, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("expected no error for %q, got %v", tc.name, err)
			}
		})
	}
}
