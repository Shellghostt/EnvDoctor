package diagnostic

import "github.com/shellghostt/envdoctor/internal/collector"

// MissingPathRemovals is a pure proposal, not an executor. The fix planner supplies
// fresh, target-specific evidence; normal diagnosis and its v1 output stay unchanged.
func MissingPathRemovals(snapshot collector.Snapshot, findings []Finding) []string {
	allowed := false
	for _, f := range findings {
		if f.RuleID == "ENV003" && f.Fix != nil && f.Fix.Reversible && !f.Fix.RequiresElevation {
			allowed = true
		}
	}
	if !allowed || len(snapshot.Errors) != 0 || snapshot.Path == nil {
		return nil
	}
	var paths []string
	for _, entry := range snapshot.Path.Entries {
		if !entry.Exists {
			paths = append(paths, entry.Raw)
		}
	}
	return paths
}
