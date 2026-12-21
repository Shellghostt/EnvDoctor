package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestM5BuiltCLIPreviewApplyHistoryAndGuardedUndo(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	binary := filepath.Join(work, "envdoctor")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, "./cmd/envdoctor")
	build.Dir = root
	if out, e := build.CombinedOutput(); e != nil {
		t.Fatalf("build: %v %s", e, out)
	}
	home := t.TempDir()
	good := filepath.Join(home, "bin")
	missing := filepath.Join(home, "gone")
	if err = os.Mkdir(good, 0700); err != nil {
		t.Fatal(err)
	}
	value := good + string(os.PathListSeparator) + missing
	body := "# synthetic fixture\nexport KEEP='SYNTHETIC_PRIVATE_VALUE'\nexport PATH='" + value + "'\n"
	if runtime.GOOS == "windows" {
		body = "# synthetic fixture\r\n$env:KEEP = 'SYNTHETIC_PRIVATE_VALUE'\r\n$env:Path = '" + value + "'\r\n"
	}
	profile := filepath.Join(home, "profile")
	if err = os.WriteFile(profile, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	environment := []string{}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(name, "HOME") && !strings.EqualFold(name, "USERPROFILE") {
			environment = append(environment, entry)
		}
	}
	environment = append(environment, "HOME="+home, "USERPROFILE="+home)
	run := func(args ...string) (int, string, string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Env = environment
		var out, stderr bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			exit, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatal(err)
			}
			code = exit.ExitCode()
		}
		return code, out.String(), stderr.String()
	}
	pathBefore := os.Getenv("PATH")
	if code, out, stderr := run("fix", "--profile", profile); code != 0 || stderr != "" || !strings.Contains(out, "Preview only") {
		t.Fatal(code, out, stderr)
	}
	if current, _ := os.ReadFile(profile); string(current) != body {
		t.Fatal("dry run mutated profile")
	}
	if _, err = os.Stat(filepath.Join(home, ".envdoctor")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote state", err)
	}
	code, out, stderr := run("fix", "--profile", profile, "--yes")
	if code != 0 || stderr != "" {
		t.Fatal(code, out, stderr)
	}
	id := regexp.MustCompile(`Recovery ID: ([a-f0-9]{32})`).FindStringSubmatch(out)
	if len(id) != 2 {
		t.Fatal("CLI did not publish a recovery ID")
	}
	if strings.Contains(out, "SYNTHETIC_PRIVATE_VALUE") {
		t.Fatal("preview disclosed unrelated profile contents")
	}
	after, err := os.ReadFile(profile)
	if err != nil || bytes.Equal(after, []byte(body)) || bytes.Contains(after, []byte(missing)) {
		t.Fatal("repair failed", err)
	}
	if code, out, stderr = run("fix", "--list"); code != 0 || stderr != "" || !strings.Contains(out, id[1]) || strings.Contains(out, "SYNTHETIC_PRIVATE_VALUE") {
		t.Fatal(code, out, stderr)
	}
	logPath := filepath.Join(home, ".envdoctor", "fixes.log")
	logBefore, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if code, out, stderr = run("fix", "--resume", id[1], "--yes"); code != 0 || stderr != "" {
		t.Fatal(code, out, stderr)
	}
	if code, out, stderr = run("fix", "--undo", id[1]); code != 0 || stderr != "" {
		t.Fatal(code, out, stderr)
	}
	logAfter, err := os.ReadFile(logPath)
	if err != nil || !bytes.Equal(logBefore, logAfter) {
		t.Fatal("undo preview mutated history", err)
	}
	external := append(append([]byte{}, after...), []byte("# changed later\n")...)
	if err = os.WriteFile(profile, external, 0600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ = run("fix", "--undo", id[1], "--yes"); code != 3 {
		t.Fatal("external edit was not protected", code)
	}
	if current, _ := os.ReadFile(profile); !bytes.Equal(current, external) {
		t.Fatal("external edit overwritten")
	}
	if err = os.WriteFile(profile, after, 0600); err != nil {
		t.Fatal(err)
	}
	if code, out, stderr = run("fix", "--undo", id[1], "--yes"); code != 0 || stderr != "" {
		t.Fatal(code, out, stderr)
	}
	if current, _ := os.ReadFile(profile); string(current) != body {
		t.Fatal("undo changed unrelated bytes")
	}
	var log struct {
		Version int `json:"version"`
		Records []struct {
			State         string `json:"state"`
			Before, After struct {
				Data []byte `json:"data"`
			}
		} `json:"records"`
	}
	data, err := os.ReadFile(logPath)
	if err != nil || json.Unmarshal(data, &log) != nil || log.Version != 1 || len(log.Records) != 1 || log.Records[0].State != "undone" || string(log.Records[0].Before.Data) != body || !bytes.Equal(log.Records[0].After.Data, after) {
		t.Fatal("incomplete before/after recovery history", err)
	}
	if os.Getenv("PATH") != pathBefore {
		t.Fatal("CLI changed parent environment")
	}
}
