package fix

import (
	"context"
	"time"
)

type Manager struct {
	Home    string
	Planner Planner
	Now     func() time.Time
	Open    func(TargetSpec) (Target, error)
	Notify  func(Record) error
	after   func(string) error
}

func (m Manager) List(ctx context.Context) ([]Record, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s, err := openState(m.Home, false)
	if err != nil {
		return nil, err
	}
	defer s.close()
	return s.load(ctx)
}
func (m Manager) phase(name string) error {
	if m.after != nil {
		return m.after(name)
	}
	return nil
}
func (m Manager) target(spec TargetSpec) (Target, error) {
	if m.Open != nil {
		return m.Open(spec)
	}
	return OpenTarget(m.Home, spec)
}
func (m Manager) Apply(ctx context.Context, target Target, plan Plan) (Record, error) {
	if ctx.Err() != nil {
		return Record{}, ctx.Err()
	}
	if !plan.Changed() || plan.RuleID != "ENV003" || plan.Target != target.Spec() || !sameMetadata(plan.Before, plan.After) {
		return Record{}, ErrScope
	}
	s, err := openState(m.Home, true)
	if err != nil {
		return Record{}, err
	}
	defer s.close()
	records, err := s.load(ctx)
	if err != nil {
		return Record{}, err
	}
	for _, r := range records {
		if r.State == "prepared" || r.State == "undo-prepared" {
			return Record{}, ErrPending
		}
	}
	if len(records) >= MaxRecords {
		return Record{}, ErrBounds
	}
	fresh, err := m.Planner.Build(ctx, target)
	if err != nil {
		return Record{}, err
	}
	if !fresh.Changed() || !fresh.Before.Equal(plan.Before) || !fresh.After.Equal(plan.After) {
		return Record{}, ErrConflict
	}
	id, err := newID()
	if err != nil {
		return Record{}, err
	}
	now := time.Now
	if m.Now != nil {
		now = m.Now
	}
	r := Record{Version: 1, ID: id, CreatedAt: now().UTC(), RuleID: "ENV003", Target: plan.Target, Before: plan.Before, After: plan.After, State: "prepared"}
	if m.Notify != nil {
		if err = m.Notify(r); err != nil {
			return Record{}, err
		}
	}
	records = append(records, r)
	index := len(records) - 1
	if err = s.save(ctx, records); err != nil {
		return r, err
	}
	if err = m.phase("prepared"); err != nil {
		return r, err
	}
	return m.advance(ctx, s, records, index, target, false)
}

func (m Manager) Resume(ctx context.Context, id string) (Record, error) {
	return m.recover(ctx, id, false)
}
func (m Manager) Undo(ctx context.Context, id string) (Record, error) {
	return m.recover(ctx, id, true)
}

func (m Manager) recover(ctx context.Context, id string, undo bool) (Record, error) {
	if ctx.Err() != nil {
		return Record{}, ctx.Err()
	}
	if !validID(id) {
		return Record{}, ErrNotFound
	}
	s, err := openState(m.Home, true)
	if err != nil {
		return Record{}, err
	}
	defer s.close()
	records, err := s.load(ctx)
	if err != nil {
		return Record{}, err
	}
	index := -1
	for n := range records {
		if records[n].ID == id {
			index = n
			break
		}
	}
	if index < 0 {
		return Record{}, ErrNotFound
	}
	r := records[index]
	if r.State == "undone" || !undo && r.State == "applied" {
		return r, nil
	}
	target, err := m.target(r.Target)
	if err != nil {
		return r, err
	}
	if target.Spec() != r.Target {
		return r, ErrScope
	}
	return m.advance(ctx, s, records, index, target, undo || r.State == "undo-prepared")
}

func (m Manager) advance(ctx context.Context, s *stateStore, records []Record, index int, target Target, undo bool) (Record, error) {
	r := records[index]
	current, err := target.Read(ctx)
	if err != nil {
		return r, err
	}
	from, to, done := r.Before, r.After, "applied"
	if undo {
		from, to, done = r.After, r.Before, "undone"
	}
	if current.Equal(to) {
		r.State = done
		records[index] = r
		return r, s.save(ctx, records)
	}
	if !current.Equal(from) {
		return r, ErrConflict
	}
	if !undo {
		fresh, e := m.Planner.Build(ctx, target)
		if e != nil {
			return r, e
		}
		if !fresh.Changed() || !fresh.Before.Equal(r.Before) || !fresh.After.Equal(r.After) {
			return r, ErrConflict
		}
	} else if r.State != "undo-prepared" {
		r.State = "undo-prepared"
		records[index] = r
		if err = s.save(ctx, records); err != nil {
			return r, err
		}
		if err = m.phase("undo-prepared"); err != nil {
			return r, err
		}
	}
	if err = ctx.Err(); err != nil {
		return r, err
	}
	direction := "apply"
	if undo {
		direction = "undo"
	}
	writeContext := context.WithValue(ctx, stageKey{}, stageIdentity{ID: r.ID, Direction: direction})
	if err = target.Swap(writeContext, from, to); err != nil {
		return r, err
	}
	phase := "target-written"
	if undo {
		phase = "undo-written"
	}
	if err = m.phase(phase); err != nil {
		return r, err
	}
	actual, err := target.Read(ctx)
	if err != nil {
		return r, err
	}
	if !actual.Equal(to) {
		return r, ErrConflict
	}
	r.State = done
	records[index] = r
	if err = s.save(ctx, records); err != nil {
		return r, err
	}
	return r, nil
}
