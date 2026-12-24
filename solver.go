// Copyright (C) 2026 Прокофьев Даниил <d@dvprokofiev.ru>
// Лицензировано под GNU Affero General Public License v3.0
// Часть проекта генератора рассадок
package main

import (
	"errors"
	"math"
	"time"

	"github.com/arrangio/core/director"
	"github.com/arrangio/core/entity"
	"github.com/arrangio/core/geometry"
	"github.com/arrangio/core/rules"
	"github.com/arrangio/core/solver"
	"github.com/arrangio/core/tags"
)

const (
	defaultSolveBudget = 100 * time.Millisecond
	enemyMinDist       = 4.0
)

type solveConfig struct {
	Budget        time.Duration
	MaxIterations int
	Seed          int64
}

func friendTargetDist(deskType string) float64 {
	if deskType == deskSingle {
		return 2.0
	}
	return 1.0
}

type studentPair struct {
	u, v int
}

// `slotX` maps a desk column to world X so desk mates are at distance 1 and aisles are at distance 2
func slotX(col int, deskType string) int64 {
	if deskType == deskSingle {
		return int64(col * 2)
	}
	return int64((col/2)*3 + (col % 2))
}

// `slotY` maps a desk row to world Y with aisle spacing between rows
func slotY(row int) int64 {
	return int64(row * 2)
}

func slotAnchor(row, col int, deskType string) geometry.Point64 {
	return geometry.Point64{X: slotX(col, deskType), Y: slotY(row), Z: 0}
}

// `axisSetRule` penalizes distance from the nearest allowed coordinate along one axis
type axisSetRule struct {
	target  rules.Selector
	axis    uint8
	allowed []int64
}

func (r *axisSetRule) IsUnary() bool { return true }

func (r *axisSetRule) Evaluate(e *entity.Entity, _ *rules.RuleContext) float64 {
	if e == nil || e.State == nil || !e.State.Placed || !r.target.Matches(e) || len(r.allowed) == 0 {
		return 0
	}
	val := e.State.Anchor.Y
	if r.axis == rules.AxisX {
		val = e.State.Anchor.X
	}
	return float64(minInt64Dist(val, r.allowed))
}

func minInt64Dist(val int64, allowed []int64) int64 {
	best := int64(math.MaxInt64)
	for _, a := range allowed {
		d := val - a
		if d < 0 {
			d = -d
		}
		if d < best {
			best = d
		}
	}
	return best
}

func addAxisRule(b *director.Builder, id uint64, axis uint8, targets []int64, weight float64) {
	if len(targets) == 0 || weight <= 0 {
		return
	}
	sel := rules.ByID(id)
	if len(targets) == 1 {
		b.AddSoftRule(&rules.AxisRestrictionRule{
			Axis:   axis,
			Op:     rules.OpEq,
			Ref:    targets[0],
			Target: sel,
		}, weight)
		return
	}
	b.AddSoftRule(&axisSetRule{
		target:  sel,
		axis:    axis,
		allowed: targets,
	}, weight)
}

func mapCoords(vals []int, fn func(int) int64) []int64 {
	if len(vals) == 0 {
		return nil
	}
	out := make([]int64, len(vals))
	for i, v := range vals {
		out[i] = fn(v)
	}
	return out
}

func deduplicatePairs(pairs [][]int, idToIndex map[int]int) []studentPair {
	seen := make(map[studentPair]struct{}, len(pairs))
	out := make([]studentPair, 0, len(pairs))
	for _, p := range pairs {
		if len(p) != 2 {
			continue
		}
		u, okU := idToIndex[p[0]]
		v, okV := idToIndex[p[1]]
		if !okU || !okV || u == v {
			continue
		}
		if u > v {
			u, v = v, u
		}
		sp := studentPair{u: u, v: v}
		if _, exists := seen[sp]; exists {
			continue
		}
		seen[sp] = struct{}{}
		out = append(out, sp)
	}
	return out
}

func buildState(req Request, deskType string) (*director.State, []studentPair, []studentPair, error) {
	rows, cols := req.ClassConfig.Rows, req.ClassConfig.Columns
	nStudents := len(req.Students)

	maxX := slotX(cols-1, deskType)
	maxY := slotY(rows - 1)
	b := director.NewBuilder(
		geometry.Point64{X: 0, Y: 0, Z: 0},
		geometry.Point64{X: maxX + 2, Y: maxY + 2, Z: 2},
		4,
	)

	slots := make([]director.SlotDef, rows*cols)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			slots[r*cols+c] = director.SlotDef{Anchor: slotAnchor(r, c, deskType)}
		}
	}
	sgIdx := b.AddSlotGroup(director.NewSlotGroup(slots))

	idToIndex := make(map[int]int, nStudents)
	def := entity.NewEntityDef(false, geometry.RotNone, nil, geometry.Box{W: 1, H: 1, D: 1}, nil)
	for i, s := range req.Students {
		idToIndex[s.ID] = i
		id := uint64(i + 1)
		e := entity.NewEntity(def, id, tags.NewMask(), geometry.Point64{})
		e.State.Placed = false
		b.AddEntities(e)
		b.SetDomain(id, director.PlacementDomain{Kind: director.DomainSlots, SlotGroup: sgIdx})
		b.SetEntitySlot(id, director.NoSlot, false)
	}

	b.AddHardRule(&rules.UnplacedPenaltyRule{
		Target:  rules.Selector{MatchAny: true},
		Penalty: 1000.0,
	})

	pw := req.PriorityWeights
	if pw.Fill > 0 {
		b.AddSoftRule(&rules.AxisRestrictionRule{
			Axis:   rules.AxisY,
			Op:     rules.OpEq,
			Ref:    0,
			Target: rules.Selector{MatchAny: true},
		}, pw.Fill)
	}

	colCoord := func(c int) int64 { return slotX(c, deskType) }
	for i, s := range req.Students {
		id := uint64(i + 1)
		addAxisRule(b, id, rules.AxisY, mapCoords(s.MedicalPreferredRows, slotY), pw.Medical)
		addAxisRule(b, id, rules.AxisX, mapCoords(s.MedicalPreferredColumns, colCoord), pw.Medical)
		addAxisRule(b, id, rules.AxisY, mapCoords(s.PreferredRows, slotY), pw.Preferences)
		addAxisRule(b, id, rules.AxisX, mapCoords(s.PreferredColumns, colCoord), pw.Preferences)
	}

	friends := deduplicatePairs(req.Preferences, idToIndex)
	friendDist := friendTargetDist(deskType)
	if pw.Friends > 0 {
		for _, p := range friends {
			b.AddSoftRule(&rules.DistanceRule{
				From:   rules.ByID(uint64(p.u + 1)),
				To:     rules.ByID(uint64(p.v + 1)),
				Bounds: rules.MaxBounds(friendDist),
				Metric: geometry.L1Metric{},
			}, pw.Friends)
		}
	}

	enemies := deduplicatePairs(req.Forbidden, idToIndex)
	if pw.Enemies > 0 {
		for _, p := range enemies {
			b.AddSoftRule(&rules.DistanceRule{
				From:   rules.ByID(uint64(p.u + 1)),
				To:     rules.ByID(uint64(p.v + 1)),
				Bounds: rules.MinBounds(enemyMinDist),
				Metric: geometry.L1Metric{},
			}, pw.Enemies)
		}
	}

	state, err := b.Build()
	if err != nil {
		return nil, nil, nil, err
	}
	return state, friends, enemies, nil
}

// `solveSeating` places students with `arrangio/core` and returns seat responses with satisfaction details
func solveSeating(req Request, cfg solveConfig) ([]SeatResponse, float64, int, error) {
	rows, cols := req.ClassConfig.Rows, req.ClassConfig.Columns
	nSeats := rows * cols
	nStudents := len(req.Students)

	if nStudents == 0 {
		return emptySeats(rows, cols), 0, 0, nil
	}

	budget := cfg.Budget
	if budget <= 0 {
		budget = defaultSolveBudget
	}
	deskType := req.ClassConfig.normalizedDeskType()

	state, friends, enemies, err := buildState(req, deskType)
	if err != nil {
		return nil, 0, 0, err
	}
	sd := director.NewScoreDirector(state)

	t0 := time.Now()
	solver.NewSlotGreedyPlacer(solver.SlotGreedyConfig{
		Seed:            cfg.Seed,
		AllowInfeasible: true,
	}).Place(sd)

	lsCfg := solver.DefaultLocalSearchConfig()
	lsCfg.Seed = cfg.Seed
	if cfg.MaxIterations > 0 {
		lsCfg.MaxIterations = cfg.MaxIterations
		lsCfg.TimeBudget = 0
	} else {
		rem := budget - time.Since(t0)
		if rem < time.Millisecond {
			rem = time.Millisecond
		}
		lsCfg.MaxIterations = 0
		lsCfg.TimeBudget = rem
	}
	lsCfg.Mode = solver.RelaxAdaptive
	lsCfg.EnableLNS = true
	res := solver.NewLocalSearchSolver(sd, lsCfg).Solve()

	placedSlots := make([]int, nStudents)
	for sIdx := 0; sIdx < nStudents; sIdx++ {
		if !state.IsPlaced(sIdx) {
			return nil, 0, res.Iterations, errors.New("solver could not place all students")
		}
		slot := int(state.SlotOf(sIdx))
		if slot < 0 || slot >= nSeats {
			return nil, 0, res.Iterations, errors.New("solver assigned an invalid slot")
		}
		placedSlots[sIdx] = slot
	}

	resp, fitness := evaluateSolution(req, deskType, placedSlots, friends, enemies)
	return resp, fitness, res.Iterations, nil
}

func emptySeats(rows, cols int) []SeatResponse {
	seats := make([]SeatResponse, rows*cols)
	for i := range seats {
		seats[i] = SeatResponse{SeatID: i, Row: i / cols, Column: i % cols, Student: "-", StudentID: -1}
	}
	return seats
}

func axisSatisfaction(val int64, allowed []int64, lambda float64) float64 {
	if len(allowed) == 0 {
		return 1.0
	}
	return math.Exp(-lambda * float64(minInt64Dist(val, allowed)))
}

func evaluateSolution(req Request, deskType string, placedSlots []int, friends, enemies []studentPair) ([]SeatResponse, float64) {
	rows, cols := req.ClassConfig.Rows, req.ClassConfig.Columns
	nStudents := len(req.Students)
	seats := emptySeats(rows, cols)
	if nStudents == 0 {
		return seats, 0
	}

	anchors := make([]geometry.Point64, nStudents)
	for i, slot := range placedSlots {
		anchors[i] = slotAnchor(slot/cols, slot%cols, deskType)
	}

	friendAdj := make([][]int, nStudents)
	for _, p := range friends {
		friendAdj[p.u] = append(friendAdj[p.u], p.v)
		friendAdj[p.v] = append(friendAdj[p.v], p.u)
	}
	enemyAdj := make([][]int, nStudents)
	for _, p := range enemies {
		enemyAdj[p.u] = append(enemyAdj[p.u], p.v)
		enemyAdj[p.v] = append(enemyAdj[p.v], p.u)
	}

	pw := req.PriorityWeights
	colCoord := func(c int) int64 { return slotX(c, deskType) }
	friendDist := friendTargetDist(deskType)
	metric := geometry.L1Metric{}
	totalFitness := 0.0

	for i, s := range req.Students {
		slot := placedSlots[i]
		r, c := slot/cols, slot%cols
		a := anchors[i]

		medRows := mapCoords(s.MedicalPreferredRows, slotY)
		medCols := mapCoords(s.MedicalPreferredColumns, colCoord)
		prefRows := mapCoords(s.PreferredRows, slotY)
		prefCols := mapCoords(s.PreferredColumns, colCoord)

		hasMed := len(medRows) > 0 || len(medCols) > 0
		medScore := 0.0
		if hasMed {
			medScore = (axisSatisfaction(a.Y, medRows, 1.0) + axisSatisfaction(a.X, medCols, 0.75)) / 2.0
		}

		hasPref := len(prefRows) > 0 || len(prefCols) > 0
		prefScore := 0.0
		if hasPref {
			prefScore = (axisSatisfaction(a.Y, prefRows, 0.25) + axisSatisfaction(a.X, prefCols, 0.25)) / 2.0
		}

		friendScore := 0.0
		if len(friendAdj[i]) > 0 {
			sum := 0.0
			for _, f := range friendAdj[i] {
				d := metric.Distance(a, anchors[f])
				if d <= friendDist {
					sum += 1.0
				} else {
					sum += friendDist / d
				}
			}
			friendScore = min(1.0, sum/float64(len(friendAdj[i])))
		}

		enemyPenalty := 0.0
		for _, e := range enemyAdj[i] {
			d := metric.Distance(a, anchors[e])
			if d < enemyMinDist {
				pen := (enemyMinDist - d) / enemyMinDist
				if pen > enemyPenalty {
					enemyPenalty = pen
				}
			}
		}

		rowBonus := 1.0
		if rows > 1 {
			rowBonus = 1.0 - float64(r)/float64(rows-1)
		}

		var d SatisfactionDetails
		pMax := 0.0
		if hasMed {
			pMax += pw.Medical
		}
		if hasPref {
			pMax += pw.Preferences
		}
		if len(friendAdj[i]) > 0 {
			pMax += pw.Friends
		}

		if pMax == 0 {
			d.Total = 1.0
			d.RowBonus = rowBonus
			d.Level = 0.9 + 0.1*rowBonus - enemyPenalty
		} else {
			d.Medical = (medScore * pw.Medical) / pMax
			d.Pref = (prefScore * pw.Preferences) / pMax
			d.Friends = (friendScore * pw.Friends) / pMax
			d.Enemies = -(enemyPenalty * pw.Enemies) / pMax
			d.Total = d.Medical + d.Pref + d.Friends + d.Enemies
			d.RowBonus = rowBonus * 0.05
			d.Level = d.Total + d.RowBonus
		}

		d.Level = max(0.0, min(1.0, d.Level))
		if hasMed && medScore < 0.99 {
			d.Complaints = append(d.Complaints, "Нарушены медицинские показания")
		}
		if enemyPenalty > 0 {
			d.Complaints = append(d.Complaints, "Рядом сидит нежелательный человек")
		}

		seats[slot] = SeatResponse{
			SeatID:       slot,
			Row:          r,
			Column:       c,
			Student:      s.Name,
			StudentID:    s.ID,
			Satisfaction: d,
		}
		totalFitness += d.Level
	}

	return seats, totalFitness / float64(nStudents)
}
