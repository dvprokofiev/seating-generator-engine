package arrangio

import (
	"time"

	"github.com/arrangio/core/director"
	"github.com/arrangio/core/entity"
	"github.com/arrangio/core/geometry"
	"github.com/arrangio/core/rules"
	"github.com/arrangio/core/solver"
	"github.com/arrangio/core/tags"

	"seating-generator/ga"
)

const defaultBudget = 100 * time.Millisecond

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// `seatStaticRule` converts precomputed per-seat `ga` scores into a non-negative `O(1)` unary penalty
type seatStaticRule struct {
	cols      int
	nSeats    int
	penalties []float64
}

func (r *seatStaticRule) IsUnary() bool { return true }

func (r *seatStaticRule) Evaluate(e *entity.Entity, _ *rules.RuleContext) float64 {
	if e == nil || e.State == nil || !e.State.Placed {
		return 0
	}
	sIdx := int(e.ID - 1)
	seat := int(e.State.Anchor.Y)*r.cols + int(e.State.Anchor.X)
	if sIdx < 0 || seat < 0 || seat >= r.nSeats {
		return 0
	}
	return r.penalties[sIdx*r.nSeats+seat]
}

// `friendPairEval` returns `1.2 - contrib` so minimizing penalty attracts friends in `ga`'s metric
type friendPairEval struct{}

func (friendPairEval) EvaluatePair(a, b *entity.Entity) float64 {
	if a == nil || b == nil || !a.State.Placed || !b.State.Placed {
		return 0
	}
	rA, cA := int(a.State.Anchor.Y), int(a.State.Anchor.X)
	rB, cB := int(b.State.Anchor.Y), int(b.State.Anchor.X)
	dist := absInt(rA-rB) + absInt(cA-cB)
	if dist <= 0 || dist > 3 {
		return 1.2
	}
	contrib := 1.0 / float64(dist)
	if dist == 1 && rA == rB && cA/2 == cB/2 {
		contrib *= 1.2
	}
	return 1.2 - contrib
}

// `enemyPairEval` returns `ga`'s quadratic proximity penalty for forbidden pairs
type enemyPairEval struct{}

func (enemyPairEval) EvaluatePair(a, b *entity.Entity) float64 {
	if a == nil || b == nil || !a.State.Placed || !b.State.Placed {
		return 0
	}
	rA, cA := int(a.State.Anchor.Y), int(a.State.Anchor.X)
	rB, cB := int(b.State.Anchor.Y), int(b.State.Anchor.X)
	dist := absInt(rA-rB) + absInt(cA-cB)
	if dist <= 0 || dist > 2 {
		return 0
	}
	if rA == rB && cA/2 == cB/2 {
		return 1.0
	}
	return 1.0 / float64(dist*dist)
}

// `Run` solves `req` using `arrangio/core` and returns `ga`-compatible response, fitness, and iterations
func Run(req ga.Request, budget time.Duration) ([]ga.Response, float64, int) {
	rows, cols := req.ClassConfig.Rows, req.ClassConfig.Columns
	nSeats := rows * cols
	nStudents := len(req.Students)
	if rows <= 0 || cols <= 0 || nStudents > nSeats {
		return nil, 0, 0
	}
	if nStudents == 0 {
		resp := make([]ga.Response, nSeats)
		for i := range resp {
			resp[i] = ga.Response{SeatID: i, Row: i / cols, Column: i % cols, Student: "-", StudentID: -1}
		}
		return resp, 0, 0
	}
	if budget <= 0 {
		budget = defaultBudget
	}

	prep := ga.Prepare(req)
	w := prep.Weights

	penalties := make([]float64, nStudents*nSeats)
	for i := 0; i < nStudents; i++ {
		maxScore := -1e18
		for seat := 0; seat < nSeats; seat++ {
			if sc := prep.StaticScores[i*nSeats+seat]; sc > maxScore {
				maxScore = sc
			}
		}
		for seat := 0; seat < nSeats; seat++ {
			penalties[i*nSeats+seat] = maxScore - prep.StaticScores[i*nSeats+seat]
		}
	}

	b := director.NewBuilder(
		geometry.Point64{X: 0, Y: 0, Z: 0},
		geometry.Point64{X: int64(cols + 1), Y: int64(rows + 1), Z: 2},
		4,
	)

	slots := make([]director.SlotDef, nSeats)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			slots[r*cols+c] = director.SlotDef{Anchor: geometry.Point64{X: int64(c), Y: int64(r), Z: 0}}
		}
	}
	sgIdx := b.AddSlotGroup(director.NewSlotGroup(slots))

	def := entity.NewEntityDef(false, geometry.RotNone, nil, geometry.Box{W: 1, H: 1, D: 1}, nil)
	for i := 0; i < nStudents; i++ {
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
	b.AddSoftRule(&seatStaticRule{
		cols:      cols,
		nSeats:    nSeats,
		penalties: penalties,
	}, 1.0)

	var fEval friendPairEval
	var eEval enemyPairEval
	for u := 0; u < nStudents; u++ {
		for v := u + 1; v < nStudents; v++ {
			if prep.Friends[u*nStudents+v] && w.FriendBonus > 0 && prep.FriendsCount[u] > 0 && prep.FriendsCount[v] > 0 {
				pw := w.FriendBonus * (1.0/(float64(prep.FriendsCount[u])*1.2) + 1.0/(float64(prep.FriendsCount[v])*1.2))
				b.AddSoftRule(&rules.PairRule{
					From: rules.ByID(uint64(u + 1)),
					To:   rules.ByID(uint64(v + 1)),
					Eval: fEval,
				}, pw)
			}
			if prep.Enemies[u*nStudents+v] && w.EnemyPenalty > 0 && prep.EnemiesCount[u] > 0 && prep.EnemiesCount[v] > 0 {
				pw := w.EnemyPenalty * (1.0/float64(prep.EnemiesCount[u]) + 1.0/float64(prep.EnemiesCount[v]))
				b.AddSoftRule(&rules.PairRule{
					From: rules.ByID(uint64(u + 1)),
					To:   rules.ByID(uint64(v + 1)),
					Eval: eEval,
				}, pw)
			}
		}
	}

	state, err := b.Build()
	if err != nil {
		return nil, 0, 0
	}
	sd := director.NewScoreDirector(state)

	t0 := time.Now()
	solver.NewSlotGreedyPlacer(solver.SlotGreedyConfig{
		Seed:            42,
		AllowInfeasible: true,
	}).Place(sd)
	rem := budget - time.Since(t0)
	if rem < time.Millisecond {
		rem = time.Millisecond
	}

	cfg := solver.DefaultLocalSearchConfig()
	cfg.Seed = 42
	cfg.TimeBudget = rem
	cfg.MaxIterations = 0
	cfg.Mode = solver.RelaxAdaptive
	cfg.EnableLNS = true
	res := solver.NewLocalSearchSolver(sd, cfg).Solve()

	seating := make([]int, nSeats)
	for i := range seating {
		seating[i] = -1
	}
	for sIdx := 0; sIdx < nStudents; sIdx++ {
		if !state.IsPlaced(sIdx) {
			continue
		}
		slot := int(state.SlotOf(sIdx))
		if slot >= 0 && slot < nSeats {
			seating[slot] = sIdx
		}
	}

	resp, fit := prep.EvaluateSeating(seating)
	return resp, fit, res.Iterations
}
