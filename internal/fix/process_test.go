package fix

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestM5RecoveryChild(t *testing.T) {
	if os.Getenv("ENVDOCTOR_M5_RECOVERY_CHILD") != "1" {
		return
	}
	home := os.Getenv("ENVDOCTOR_M5_TEST_HOME")
	rel, e := filepath.Rel(os.TempDir(), home)
	if e != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		t.Fatal("child fixture is not in the temporary tree")
	}
	phase := os.Getenv("ENVDOCTOR_M5_TEST_PHASE")
	pause := func() error {
		_, _ = fmt.Fprintln(os.Stdout, "paused")
		for {
			time.Sleep(time.Hour)
		}
	}
	target := ProfileTarget{Home: home, Path: filepath.Join(home, "profile")}
	if phase == "staged" {
		target.beforeReplace = pause
	}
	m := Manager{Home: home, after: func(at string) error {
		if at == phase {
			return pause()
		}
		return nil
	}}
	r, err := m.Apply(t.Context(), target, planFor(t, target))
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(phase, "undo-") {
		if _, err = m.Undo(t.Context(), r.ID); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("child did not reach the selected interruption point")
}

func TestM5KilledProcessReleasesLockAndResumesWithoutHalfProfile(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"prepared", "staged", "target-written", "undo-prepared", "undo-written"} {
		t.Run(phase, func(t *testing.T) {
			home, target, _, _ := testProfile(t)
			p := planFor(t, target)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, executable, "-test.run=^TestM5RecoveryChild$", "-test.timeout=30s")
			cmd.Env = append(os.Environ(), "ENVDOCTOR_M5_RECOVERY_CHILD=1", "ENVDOCTOR_M5_TEST_HOME="+home, "ENVDOCTOR_M5_TEST_PHASE="+phase)
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			waited := false
			defer func() {
				if !waited {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			}()
			ready := make(chan bool, 1)
			go func() {
				scanner := bufio.NewScanner(stdout)
				for scanner.Scan() {
					if scanner.Text() == "paused" {
						ready <- true
						return
					}
				}
				ready <- false
			}()
			select {
			case ok := <-ready:
				if !ok {
					_ = cmd.Wait()
					waited = true
					t.Fatal("child failed before pause", stderr.String())
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			m := Manager{Home: home}
			records, err := m.List(ctx)
			if err != nil || len(records) != 1 {
				t.Fatal("missing durable intent", err)
			}
			id := records[0].ID
			if _, err = m.Resume(ctx, id); err != ErrBusy {
				t.Fatal("another process bypassed the lock", err)
			}
			switch phase {
			case "prepared", "staged", "undo-written":
				sameTarget(t, target, p.Before)
			default:
				sameTarget(t, target, p.After)
			}
			if err = cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = cmd.Wait()
			waited = true
			r, err := m.Resume(ctx, id)
			if err != nil {
				t.Fatal("could not recover killed process", err)
			}
			if strings.HasPrefix(phase, "undo-") {
				if r.State != "undone" {
					t.Fatal(r.State)
				}
				sameTarget(t, target, p.Before)
			} else {
				if r.State != "applied" {
					t.Fatal(r.State)
				}
				sameTarget(t, target, p.After)
			}
			stages, err := filepath.Glob(filepath.Join(home, ".envdoctor-fix-"+id+"*.tmp"))
			if err != nil || len(stages) != 0 {
				t.Fatal("recovery left its owned target stage", err, stages)
			}
		})
	}
}
