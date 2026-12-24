// Copyright (C) 2026 Прокофьев Даниил <d@dvprokofiev.ru>
// Лицензировано под GNU Affero General Public License v3.0
// Часть проекта генератора рассадок
package main

import (
	"errors"
	"fmt"
	"math"
)

const (
	minGridDim  = 1
	maxGridDim  = 40
	maxSeats    = 200
	maxStudents = 80
)

// `validateRequest` checks bounds and invariants of `req` before solving
func validateRequest(req Request) error {
	rows := req.ClassConfig.Rows
	cols := req.ClassConfig.Columns

	if rows < minGridDim || rows > maxGridDim {
		return fmt.Errorf("rows must be between %d and %d", minGridDim, maxGridDim)
	}
	if cols < minGridDim || cols > maxGridDim {
		return fmt.Errorf("columns must be between %d and %d", minGridDim, maxGridDim)
	}

	dt := req.ClassConfig.DeskType
	if dt != "" && dt != deskDouble && dt != deskSingle {
		return fmt.Errorf("invalid deskType %q: must be %q or %q", dt, deskDouble, deskSingle)
	}

	seats := rows * cols
	if seats > maxSeats {
		return fmt.Errorf("classroom cannot have more than %d seats", maxSeats)
	}

	if len(req.Students) > maxStudents {
		return fmt.Errorf("too many students: max is %d", maxStudents)
	}
	if len(req.Students) > seats {
		return errors.New("classroom is too small for this many students")
	}

	seen := make(map[int]struct{}, len(req.Students))
	for _, s := range req.Students {
		if _, exists := seen[s.ID]; exists {
			return fmt.Errorf("duplicate student ID: %d", s.ID)
		}
		seen[s.ID] = struct{}{}
	}

	pw := req.PriorityWeights
	weights := []struct {
		name string
		val  float64
	}{
		{"medical", pw.Medical},
		{"preferences", pw.Preferences},
		{"friends", pw.Friends},
		{"enemies", pw.Enemies},
		{"fill", pw.Fill},
	}
	for _, w := range weights {
		if !isValidWeight(w.val) {
			return fmt.Errorf("invalid priority weight %s: must be a finite non-negative number", w.name)
		}
	}

	if err := validatePairs("preferences", req.Preferences); err != nil {
		return err
	}
	if err := validatePairs("forbidden", req.Forbidden); err != nil {
		return err
	}

	return nil
}

// `isValidWeight` returns true when `v` is finite and not negative
func isValidWeight(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

// `validatePairs` checks that every entry in `pairs` has two distinct student IDs
func validatePairs(kind string, pairs [][]int) error {
	for i, pair := range pairs {
		if len(pair) != 2 {
			return fmt.Errorf("invalid %s pair at index %d: must contain exactly 2 student IDs", kind, i)
		}
		if pair[0] == pair[1] {
			return fmt.Errorf("invalid %s pair at index %d: student cannot be paired with self", kind, i)
		}
	}
	return nil
}
