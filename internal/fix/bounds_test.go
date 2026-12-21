package fix

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestM5InputAndHistoryBoundsRejectBeforeTargetChanges(t *testing.T) {
	home, target, _, _ := testProfile(t)
	p := planFor(t, target)
	m := Manager{Home: home}
	r, err := m.Apply(t.Context(), target, p)
	if err != nil {
		t.Fatal(err)
	}
	s, err := openState(home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	records, err := s.load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	filled := make([]Record, MaxRecords)
	for n := range filled {
		filled[n] = r
		filled[n].ID, err = newID()
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = s.save(t.Context(), filled); err != nil {
		t.Fatal(err)
	}
	s.close()
	s = nil
	if _, err = m.Apply(t.Context(), target, p); !errors.Is(err, ErrBounds) {
		t.Fatal("full history accepted another operation", err)
	}
	sameTarget(t, target, p.After)
	s, err = openState(home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if _, err = s.load(t.Context()); err != nil {
		t.Fatal(err)
	}
	large := make([]Record, 7)
	padding := bytes.Repeat([]byte("#"), MaxProfile-len(p.Before.Data)-1)
	padding = append(padding, '\n')
	for n := range large {
		large[n] = records[0]
		large[n].ID, err = newID()
		if err != nil {
			t.Fatal(err)
		}
		large[n].Before.Data = append(append([]byte{}, padding...), p.Before.Data...)
		large[n].After.Data = append(append([]byte{}, padding...), p.After.Data...)
	}
	if err = s.save(t.Context(), large); !errors.Is(err, ErrBounds) {
		t.Fatal("oversized journal accepted", err)
	}
	sameTarget(t, target, p.After)
	if _, _, _, err = profileSpan(bytes.Repeat([]byte("\n"), 4097)); !errors.Is(err, ErrBounds) {
		t.Fatal("unbounded profile line count", err)
	}
	if _, _, _, err = profileSpan(make([]byte, MaxProfile+1)); !errors.Is(err, ErrBounds) {
		t.Fatal(err)
	}
}

func TestM5JournalCanonicalFormAndPrivatePermissions(t *testing.T) {
	home, target, _, _ := testProfile(t)
	p := planFor(t, target)
	m := Manager{Home: home}
	_, err := m.Apply(t.Context(), target, p)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(home, ".envdoctor", "fixes.log")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(file)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("journal is not private", err)
		}
		info, err = os.Stat(filepath.Dir(file))
		if err != nil || info.Mode().Perm() != 0700 {
			t.Fatal("state directory is not private", err)
		}
	}
	duplicate := bytes.Replace(data, []byte(`{"version":1,`), []byte(`{"version":1,"version":1,`), 1)
	if bytes.Equal(duplicate, data) {
		t.Fatal("fixture did not add duplicate field")
	}
	if err = os.WriteFile(file, duplicate, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = m.List(t.Context()); !errors.Is(err, ErrJournal) {
		t.Fatal("accepted duplicate history field", err)
	}
	sameTarget(t, target, p.After)
}

func TestM5ReadonlyAndLargePathInputsRemainUnchanged(t *testing.T) {
	_, target, _, _ := testProfile(t)
	if err := os.Chmod(target.Path, 0400); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(target.Path, 0600) }()
	if _, err := (Planner{}).Build(t.Context(), target); !errors.Is(err, ErrScope) {
		t.Fatal("read-only profile accepted", err)
	}
	if err := os.Chmod(target.Path, 0600); err != nil {
		t.Fatal(err)
	}
	before, err := target.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	large, err := target.WithValue(before, strings.Repeat("x", MaxPath+1))
	if err != nil {
		t.Fatal(err)
	}
	if err = target.Swap(t.Context(), before, large); err != nil {
		t.Fatal(err)
	}
	if _, err = (Planner{}).Build(t.Context(), target); !errors.Is(err, ErrBounds) {
		t.Fatal("PATH bound not enforced", err)
	}
}

func TestM5RecoveryNamespaceCannotBeSelectedAsProfile(t *testing.T) {
	home, target, _, _ := testProfile(t)
	before, err := os.ReadFile(target.Path)
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(home, ".envdoctor")
	if err = os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, ".fixes.log.stage")
	if err = os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenTarget(home, TargetSpec{Kind: "profile", Path: path}); !errors.Is(err, ErrScope) {
		t.Fatal("selected a recovery-state file", err)
	}
	if data, e := os.ReadFile(path); e != nil || !bytes.Equal(data, before) {
		t.Fatal("changed recovery namespace", e)
	}
}
