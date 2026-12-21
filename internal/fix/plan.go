package fix

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/shellghostt/envdoctor/internal/collector"
	"github.com/shellghostt/envdoctor/internal/diagnostic"
	"github.com/shellghostt/envdoctor/internal/system"
)

type Planner struct {
	Engine *diagnostic.Engine
	Stat   func(string) (os.FileInfo, error)
}

func literalPath(raw string) (string, bool) {
	if raw == "" || len(raw) > 4096 {
		return "", false
	}
	for _, r := range raw {
		if r < 32 || r == 127 {
			return "", false
		}
	}
	path := raw
	if os.PathListSeparator == ';' && len(path) >= 2 && strings.HasPrefix(path, `"`) && strings.HasSuffix(path, `"`) {
		path = path[1 : len(path)-1]
	}
	return path, filepath.IsAbs(path) && !strings.ContainsAny(path, "%$`") && !strings.HasPrefix(path, `\\`) && !strings.HasPrefix(path, "//")
}

func (p Planner) Build(ctx context.Context, target Target) (Plan, error) {
	before, err := target.Read(ctx)
	if err != nil {
		return Plan{}, err
	}
	value, err := target.Value(before)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{RuleID: "ENV003", Target: target.Spec(), Before: before, After: before, BeforeValue: value, AfterValue: value}
	if len(value) > MaxPath || !utf8.ValidString(value) {
		return Plan{}, ErrBounds
	}
	parts := strings.Split(value, string(os.PathListSeparator))
	if len(parts) > MaxEntries {
		return Plan{}, ErrBounds
	}
	stat := p.Stat
	if stat == nil {
		stat = system.Stat
	}
	snapshot := collector.Snapshot{Path: &collector.PathInfo{}}
	keepDirectory := false
	for n, raw := range parts {
		if ctx.Err() != nil {
			return Plan{}, ctx.Err()
		}
		if len(raw) > 4096 {
			return Plan{}, ErrBounds
		}
		for _, r := range raw {
			if r < 32 || r == 127 {
				return Plan{}, ErrManual
			}
		}
		path, literal := literalPath(raw)
		if !literal {
			continue
		}
		info, readErr := stat(path)
		if readErr != nil && !system.IsMissingPath(readErr) {
			return Plan{}, ErrTarget
		}
		exists := readErr == nil
		isDir := exists && info.IsDir()
		keepDirectory = keepDirectory || isDir
		snapshot.Path.Entries = append(snapshot.Path.Entries, collector.PathEntry{Raw: raw, Position: n, Exists: exists, IsDir: isDir})
	}
	engine := p.Engine
	if engine == nil {
		engine = diagnostic.DefaultEngine()
	}
	findings, err := engine.Evaluate(snapshot, diagnostic.Filter{RuleID: "ENV003"})
	if err != nil {
		return Plan{}, ErrTarget
	}
	for _, f := range findings {
		if f.Fix != nil && (f.Fix.RequiresElevation || !f.Fix.Reversible) {
			plan.Manual = true
			plan.Commands = append(plan.Commands, f.Fix.Commands...)
			plan.Reason = "elevation-required or irreversible advice is manual only"
			return plan, nil
		}
	}
	removed := diagnostic.MissingPathRemovals(snapshot, findings)
	if len(removed) == 0 {
		return plan, nil
	}
	if !keepDirectory {
		plan.Manual = true
		plan.Reason = "no inspected existing directory would remain"
		return plan, nil
	}
	missing := map[string]bool{}
	for _, raw := range removed {
		missing[raw] = true
	}
	kept := make([]string, 0, len(parts))
	for _, raw := range parts {
		if !missing[raw] {
			kept = append(kept, raw)
		}
	}
	plan.Removed = removed
	plan.AfterValue = strings.Join(kept, string(os.PathListSeparator))
	plan.After, err = target.WithValue(before, plan.AfterValue)
	return plan, err
}
