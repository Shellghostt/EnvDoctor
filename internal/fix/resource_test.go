package fix

import (
	"os"
	"runtime"
	"testing"
	"time"
)

func TestM5RepeatedApplyUndoReleasesResources(t *testing.T) {
	home, target, _, _ := testProfile(t)
	m := Manager{Home: home}
	p := planFor(t, target)
	r, err := m.Apply(t.Context(), target, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Undo(t.Context(), r.ID); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	goroutines := runtime.NumGoroutine()
	started := time.Now()
	for n := 0; n < 12; n++ {
		p = planFor(t, target)
		r, err = m.Apply(t.Context(), target, p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = m.Undo(t.Context(), r.ID); err != nil {
			t.Fatal(err)
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	delta := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	if delta > 8<<20 || runtime.NumGoroutine() > goroutines+2 {
		t.Fatal("fix lifecycle retained excessive resources", delta)
	}
	sameTarget(t, target, p.Before)
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if len(entry.Name()) > 15 && entry.Name()[:15] == ".envdoctor-fix-" {
			t.Fatal("owned stage leaked")
		}
	}
	t.Logf("lifecycles=12 elapsed=%s heap_before=%d heap_after=%d retained=%d goroutine_delta=%d", time.Since(started), before.HeapAlloc, after.HeapAlloc, delta, runtime.NumGoroutine()-goroutines)
}
