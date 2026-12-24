// Copyright (C) 2026 Прокофьев Даниил <d@dvprokofiev.ru>
// Лицензировано под GNU Affero General Public License v3.0
// Часть проекта генератора рассадок
package main

const (
	deskDouble = "double"
	deskSingle = "single"
)

type ClassConfig struct {
	Rows     int
	Columns  int
	DeskType string `json:"deskType"`
}

// `normalizedDeskType` returns `deskSingle` for single desks and `deskDouble` otherwise
func (c ClassConfig) normalizedDeskType() string {
	if c.DeskType == deskSingle {
		return deskSingle
	}
	return deskDouble
}

type Student struct {
	ID                      int
	Name                    string
	PreferredColumns        []int
	PreferredRows           []int
	MedicalPreferredColumns []int
	MedicalPreferredRows    []int
}

type Request struct {
	Students        []Student
	Preferences     [][]int
	Forbidden       [][]int
	ClassConfig     ClassConfig
	PriorityWeights PriorityWeights
}

type PriorityWeights struct {
	Medical     float64
	Preferences float64
	Friends     float64
	Enemies     float64
	Fill        float64
}

type SatisfactionDetails struct {
	Total      float64
	Medical    float64
	Friends    float64
	Enemies    float64
	Pref       float64
	RowBonus   float64
	Level      float64
	Complaints []string
}

type SeatResponse struct {
	SeatID       int
	Row          int
	Column       int
	Student      string
	StudentID    int
	Satisfaction SatisfactionDetails
}

type Response struct {
	Seating []SeatResponse
	Fitness float64
	Date    int64
	ID      string
}
