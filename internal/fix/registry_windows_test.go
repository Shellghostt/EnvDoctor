//go:build windows

package fix

import (
	"errors"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestM5IsolatedRegistryValueTypeApplyAndUndo(t *testing.T) {
	for _, kind := range []uint32{registry.SZ, registry.EXPAND_SZ} {
		t.Run(string(rune('0'+kind)), func(t *testing.T) {
			home, _, good, missing := testProfile(t)
			id, err := newID()
			if err != nil {
				t.Fatal(err)
			}
			base := `Software\EnvDoctorM5Tests`
			path := base + `\` + id
			key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = key.Close()
				_ = registry.DeleteKey(registry.CURRENT_USER, path)
				_ = registry.DeleteKey(registry.CURRENT_USER, base)
			})
			before := strings.Join([]string{good, missing, "%UNRESOLVED%"}, ";")
			if kind == registry.SZ {
				err = key.SetStringValue("Path", before)
			} else {
				err = key.SetExpandStringValue("Path", before)
			}
			if err != nil {
				t.Fatal(err)
			}
			target := registryTarget{keyPath: path}
			p := planFor(t, target)
			if p.After.ValueType != kind {
				t.Fatal("changed registry value type")
			}
			m := Manager{Home: home, Open: func(spec TargetSpec) (Target, error) {
				if spec != target.Spec() {
					return nil, ErrScope
				}
				return target, nil
			}}
			environment := os.Getenv("PATH")
			r, err := m.Apply(t.Context(), target, p)
			if err != nil {
				t.Fatal(err)
			}
			value, actualType, err := key.GetStringValue("Path")
			if err != nil || actualType != kind || value != good+";%UNRESOLVED%" {
				t.Fatal("registry apply mismatch", err)
			}
			if _, err = m.Undo(t.Context(), r.ID); err != nil {
				t.Fatal(err)
			}
			value, actualType, err = key.GetStringValue("Path")
			if err != nil || actualType != kind || value != before {
				t.Fatal("registry undo mismatch", err)
			}
			if os.Getenv("PATH") != environment {
				t.Fatal("changed actual process PATH")
			}
			if err = key.SetStringsValue("Path", []string{"not a PATH string"}); err != nil {
				t.Fatal(err)
			}
			if _, err = target.Read(t.Context()); !errors.Is(err, ErrManual) {
				t.Fatal("unsupported registry kind accepted", err)
			}
			if err = key.SetStringValue("Path", strings.Repeat("x", MaxPath+1)); err != nil {
				t.Fatal(err)
			}
			if _, err = target.Read(t.Context()); !errors.Is(err, ErrBounds) {
				t.Fatal("unbounded registry input", err)
			}
		})
	}
}
