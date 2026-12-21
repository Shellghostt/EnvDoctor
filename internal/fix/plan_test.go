package fix

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testProfile(t *testing.T) (string, ProfileTarget, string, string) {
	t.Helper()
	home := t.TempDir()
	good := filepath.Join(home, "bin")
	missing := filepath.Join(home, "missing")
	if err := os.Mkdir(good, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "profile")
	value := good + string(os.PathListSeparator) + missing
	line := "export PATH='" + value + "'\n"
	extra := "export KEEP='synthetic unchanged'\n"
	if runtime.GOOS == "windows" {
		line = "$env:Path = '" + value + "'\r\n"
		extra = "$env:KEEP = 'synthetic unchanged'\r\n"
	}
	if err := os.WriteFile(path, []byte("# synthetic fixture\n"+extra+line+"# tail\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return home, ProfileTarget{Home: home, Path: path}, good, missing
}

func TestPlanPreviewAndExactProfileUndo(t *testing.T) {
	_, target, good, missing := testProfile(t)
	before, err := target.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	plan, err := (Planner{}).Build(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Changed() || len(plan.Removed) != 1 || plan.Removed[0] != missing || plan.AfterValue != good {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	current, err := target.Read(t.Context())
	if err != nil || !before.Equal(current) {
		t.Fatal("planning mutated profile", err)
	}
	if err = target.Swap(t.Context(), plan.Before, plan.After); err != nil {
		t.Fatal(err)
	}
	current, err = target.Read(t.Context())
	if err != nil || !current.Equal(plan.After) {
		t.Fatalf("apply metadata/content mismatch: err=%v mode=%o want=%o ACL=%q want=%q", err, current.Mode, plan.After.Mode, current.ACL, plan.After.ACL)
	}
	if !bytes.Contains(current.Data, []byte("synthetic unchanged")) {
		t.Fatal("unrelated assignment changed")
	}
	if err = target.Swap(t.Context(), plan.After, plan.Before); err != nil {
		t.Fatal(err)
	}
	current, err = target.Read(t.Context())
	if err != nil || !current.Equal(before) {
		t.Fatal("undo did not restore exact profile", err)
	}
}

func TestPlanRetainsUnknownEmptyAndDuplicateEntries(t *testing.T) {
	_, target, good, missing := testProfile(t)
	before, err := target.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	parts := []string{"", good, missing, good, "relative", "%UNKNOWN%", ""}
	value := strings.Join(parts, string(os.PathListSeparator))
	image, err := target.WithValue(before, value)
	if err != nil {
		t.Fatal(err)
	}
	if err = target.Swap(t.Context(), before, image); err != nil {
		t.Fatal(err)
	}
	plan, err := (Planner{}).Build(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{"", good, good, "relative", "%UNKNOWN%", ""}, string(os.PathListSeparator))
	if plan.AfterValue != want {
		t.Fatalf("changed unowned entries: %q", plan.AfterValue)
	}
}

func TestPlannerFailsClosedForDeniedMetadataCancellationAndEmptyResult(t *testing.T) {
	_, target, good, missing := testProfile(t)
	_, err := (Planner{Stat: func(path string) (os.FileInfo, error) {
		if path == missing {
			return nil, os.ErrPermission
		}
		return os.Stat(path)
	}}).Build(t.Context(), target)
	if !errors.Is(err, ErrTarget) {
		t.Fatal("denied inspection became absence", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = (Planner{}).Build(ctx, target); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	image, err := target.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	next, err := target.WithValue(image, missing)
	if err != nil {
		t.Fatal(err)
	}
	if err = target.Swap(t.Context(), image, next); err != nil {
		t.Fatal(err)
	}
	plan, err := (Planner{}).Build(t.Context(), target)
	if err != nil || !plan.Manual || plan.Changed() {
		t.Fatal("removed the last safe directory", err, good)
	}
}

func TestProfilesRejectProgramsMultipleAssignmentsAndLinks(t *testing.T) {
	home, target, _, _ := testProfile(t)
	for _, body := range []string{"echo surprise\nexport PATH='/missing'\n", "export PATH='$HOME:$PATH'\nexport PATH='/other'\n", "cat <<'EOF'\nexport PATH='/missing'\nEOF\n"} {
		if runtime.GOOS == "windows" {
			body = "Write-Host surprise\n$env:Path = 'C:\\missing'\n"
		}
		if err := os.WriteFile(target.Path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := (Planner{}).Build(t.Context(), target); !errors.Is(err, ErrManual) {
			t.Fatal("program accepted", err)
		}
	}
	outside := filepath.Join(t.TempDir(), "profile")
	if err := os.WriteFile(outside, []byte("never change"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenTarget(home, TargetSpec{Kind: "profile", Path: outside}); !errors.Is(err, ErrScope) {
		t.Fatal(err)
	}
	link := filepath.Join(home, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("host cannot create symbolic links")
	}
	if _, err := OpenTarget(home, TargetSpec{Kind: "profile", Path: link}); !errors.Is(err, ErrScope) {
		t.Fatal("followed profile symlink", err)
	}
}

func TestProfileSwapRejectsExternalEdit(t *testing.T) {
	_, target, _, _ := testProfile(t)
	plan, err := (Planner{}).Build(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(target.Path, []byte("# externally edited\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = target.Swap(t.Context(), plan.Before, plan.After); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target.Path)
	if err != nil || string(data) != "# externally edited\n" {
		t.Fatal("external edit overwritten", err)
	}
}
