package fix

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func planFor(t *testing.T, target Target) Plan {
	t.Helper()
	p, e := (Planner{}).Build(t.Context(), target)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func sameTarget(t *testing.T, target Target, want Image) {
	t.Helper()
	got, e := target.Read(t.Context())
	if e != nil || !got.Equal(want) {
		t.Fatal("unexpected target image", e)
	}
}

func TestManagerPreviewApplyHistoryAndExactUndo(t *testing.T) {
	home, target, _, _ := testProfile(t)
	environment := os.Getenv("PATH")
	p := planFor(t, target)
	if _, err := os.Lstat(filepath.Join(home, ".envdoctor")); !os.IsNotExist(err) {
		t.Fatal("preview created state", err)
	}
	m := Manager{Home: home}
	list, err := m.List(t.Context())
	if err != nil || len(list) != 0 {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(home, ".envdoctor")); !os.IsNotExist(err) {
		t.Fatal("listing created state", err)
	}
	r, err := m.Apply(t.Context(), target, p)
	if err != nil {
		t.Fatal(err)
	}
	if r.State != "applied" || !validID(r.ID) {
		t.Fatal(r.State, r.ID)
	}
	sameTarget(t, target, p.After)
	list, err = m.List(t.Context())
	if err != nil || len(list) != 1 || !list[0].Before.Equal(p.Before) || !list[0].After.Equal(p.After) {
		t.Fatal("before/after history missing", err)
	}
	r, err = m.Undo(t.Context(), r.ID)
	if err != nil || r.State != "undone" {
		t.Fatal(err, r.State)
	}
	sameTarget(t, target, p.Before)
	if _, err = m.Undo(t.Context(), r.ID); err != nil {
		t.Fatal("repeated undo", err)
	}
	if os.Getenv("PATH") != environment {
		t.Fatal("changed process PATH")
	}
}

func TestInterruptedApplyAndUndoResumeFromEitherImage(t *testing.T) {
	for _, phase := range []string{"prepared", "target-written", "undo-prepared", "undo-written"} {
		t.Run(phase, func(t *testing.T) {
			home, target, _, _ := testProfile(t)
			p := planFor(t, target)
			m := Manager{Home: home}
			m.after = func(at string) error {
				if at == phase {
					return io.ErrUnexpectedEOF
				}
				return nil
			}
			var r Record
			var err error
			if phase == "prepared" || phase == "target-written" {
				r, err = m.Apply(t.Context(), target, p)
			} else {
				r, err = m.Apply(t.Context(), target, p)
				if err != nil {
					t.Fatal(err)
				}
				r, err = m.Undo(t.Context(), r.ID)
			}
			if !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatal("interruption was not injected", err)
			}
			restarted := Manager{Home: home}
			r, err = restarted.Resume(t.Context(), r.ID)
			if err != nil {
				t.Fatal(err)
			}
			if phase == "prepared" || phase == "target-written" {
				if r.State != "applied" {
					t.Fatal(r.State)
				}
				sameTarget(t, target, p.After)
			} else {
				if r.State != "undone" {
					t.Fatal(r.State)
				}
				sameTarget(t, target, p.Before)
			}
		})
	}
}

func TestPreparedFixCanBeCancelledAndBlocksAnotherApply(t *testing.T) {
	home, target, _, _ := testProfile(t)
	p := planFor(t, target)
	m := Manager{Home: home, after: func(string) error { return io.ErrUnexpectedEOF }}
	r, err := m.Apply(t.Context(), target, p)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	plain := Manager{Home: home}
	if _, err = plain.Apply(t.Context(), target, p); !errors.Is(err, ErrPending) {
		t.Fatal("pending fix was ignored", err)
	}
	r, err = plain.Undo(t.Context(), r.ID)
	if err != nil || r.State != "undone" {
		t.Fatal(err, r.State)
	}
	sameTarget(t, target, p.Before)
}

func TestFreshEvidenceAndExternalEditsPreventOverwrite(t *testing.T) {
	home, target, _, missing := testProfile(t)
	p := planFor(t, target)
	m := Manager{Home: home}
	if err := os.Mkdir(missing, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Apply(t.Context(), target, p); !errors.Is(err, ErrConflict) {
		t.Fatal("used stale absence", err)
	}
	sameTarget(t, target, p.Before)
	if err := os.Remove(missing); err != nil {
		t.Fatal(err)
	}
	r, err := m.Apply(t.Context(), target, p)
	if err != nil {
		t.Fatal(err)
	}
	external := append(append([]byte{}, p.After.Data...), []byte("# external edit\n")...)
	if err = os.WriteFile(target.Path, external, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Undo(t.Context(), r.ID); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target.Path)
	if err != nil || !bytes.Equal(data, external) {
		t.Fatal("overwrote external edit", err)
	}
}

func TestManagerOutputFailureCancellationAndExclusiveLock(t *testing.T) {
	home, target, _, _ := testProfile(t)
	p := planFor(t, target)
	m := Manager{Home: home, Notify: func(Record) error { return io.ErrClosedPipe }}
	if _, err := m.Apply(t.Context(), target, p); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	sameTarget(t, target, p.Before)
	list, err := m.List(t.Context())
	if err != nil || len(list) != 0 {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = m.Apply(ctx, target, p); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	lock, err := openState(home, true)
	if err != nil {
		t.Fatal(err)
	}
	m.Notify = nil
	if _, err = m.Apply(t.Context(), target, p); !errors.Is(err, ErrBusy) {
		lock.close()
		t.Fatal(err)
	}
	lock.close()
	if _, err = m.Apply(t.Context(), target, p); err != nil {
		t.Fatal("lock was not released", err)
	}
}

func TestCorruptJournalAndOutsideHomeRecordFailClosed(t *testing.T) {
	for _, kind := range []string{"corrupt", "outside"} {
		t.Run(kind, func(t *testing.T) {
			home, target, _, _ := testProfile(t)
			p := planFor(t, target)
			m := Manager{Home: home}
			r, err := m.Apply(t.Context(), target, p)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "corrupt" {
				file := filepath.Join(home, ".envdoctor", "fixes.log")
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				data = bytes.Replace(data, []byte(`"state":"applied"`), []byte(`"state":"undone"`), 1)
				if err = os.WriteFile(file, data, 0600); err != nil {
					t.Fatal(err)
				}
				if _, err = m.Undo(t.Context(), r.ID); !errors.Is(err, ErrJournal) {
					t.Fatal(err)
				}
			} else {
				outside := filepath.Join(t.TempDir(), "outside")
				if err = os.WriteFile(outside, p.After.Data, 0600); err != nil {
					t.Fatal(err)
				}
				s, err := openState(home, true)
				if err != nil {
					t.Fatal(err)
				}
				records, err := s.load(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				records[0].Target.Path = outside
				if err = s.save(t.Context(), records); err != nil {
					t.Fatal(err)
				}
				s.close()
				if _, err = m.Undo(t.Context(), r.ID); !errors.Is(err, ErrScope) {
					t.Fatal(err)
				}
				data, err := os.ReadFile(outside)
				if err != nil || !bytes.Equal(data, p.After.Data) {
					t.Fatal(err)
				}
			}
			sameTarget(t, target, p.After)
		})
	}
}
