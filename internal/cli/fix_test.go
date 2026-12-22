package cli_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/shellghostt/envdoctor/internal/cli"
	"github.com/shellghostt/envdoctor/internal/collector"
	"github.com/shellghostt/envdoctor/internal/diagnostic"
	"github.com/shellghostt/envdoctor/internal/fix"
)

func fixFixture(t *testing.T) (string, string, []byte) {
	t.Helper()
	home := t.TempDir()
	good := filepath.Join(home, "bin")
	if err := os.Mkdir(good, 0700); err != nil {
		t.Fatal(err)
	}
	value := good + string(os.PathListSeparator) + filepath.Join(home, "missing")
	line := "export PATH='" + value + "'\n"
	if runtime.GOOS == "windows" {
		line = "$env:Path = '" + value + "'\r\n"
	}
	path := filepath.Join(home, "profile")
	data := []byte("# unrelated comment\n" + line)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return home, path, data
}

type stoppedFixTarget struct{ fix.Target }

func (t stoppedFixTarget) Swap(ctx context.Context, before, after fix.Image) error {
	if err := t.Target.Swap(ctx, before, after); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}

func TestM5CLIResumesPersistedTargetWithoutRepeatingItsChange(t *testing.T) {
	home, path, before := fixFixture(t)
	target, err := fix.DefaultTarget(home, path, "")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := (fix.Planner{}).Build(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	r, err := (fix.Manager{Home: home}).Apply(t.Context(), stoppedFixTarget{target}, plan)
	if err != io.ErrUnexpectedEOF {
		t.Fatal("did not interrupt after replacement", err)
	}
	logPath := filepath.Join(home, ".envdoctor", "fixes.log")
	logBefore, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code, errOut := runFix(home, &out, nil, "--resume", r.ID)
	if code != 0 || errOut != "" {
		t.Fatal(code, errOut, out.String())
	}
	logAfter, err := os.ReadFile(logPath)
	if err != nil || !bytes.Equal(logBefore, logAfter) {
		t.Fatal("resume preview changed intent", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	code, errOut = runFix(home, &out, nil, "--resume", r.ID, "--yes")
	if code != 0 || errOut != "" || !strings.Contains(out.String(), "applied") {
		t.Fatal(code, errOut, out.String())
	}
	updated, err := os.Stat(path)
	if err != nil || !info.ModTime().Equal(updated.ModTime()) {
		t.Fatal("resume repeated the target write", err)
	}
	out.Reset()
	code, errOut = runFix(home, &out, nil, "--undo", r.ID, "--yes")
	if code != 0 || errOut != "" {
		t.Fatal(code, errOut)
	}
	if actual, _ := os.ReadFile(path); !bytes.Equal(actual, before) {
		t.Fatal("resumed fix could not be undone")
	}
}
func runFix(home string, writer io.Writer, engine *diagnostic.Engine, args ...string) (int, string) {
	var errors bytes.Buffer
	app := cli.App{Stdout: writer, Stderr: &errors, HomeDir: func() (string, error) { return home, nil }, Getenv: func(string) string { return "" }, Engine: engine}
	return cli.Main(append([]string{"envdoctor", "fix"}, args...), app), errors.String()
}

func TestM5FixCLIReadonlyPreviewApplyListAndUndo(t *testing.T) {
	home, path, before := fixFixture(t)
	var out bytes.Buffer
	code, errOut := runFix(home, &out, nil, "--profile", path)
	if code != 0 || errOut != "" || !strings.Contains(out.String(), "Preview only") {
		t.Fatal(code, errOut, out.String())
	}
	if actual, _ := os.ReadFile(path); !bytes.Equal(actual, before) {
		t.Fatal("dry run changed profile")
	}
	if _, err := os.Stat(filepath.Join(home, ".envdoctor")); !os.IsNotExist(err) {
		t.Fatal("dry run created history", err)
	}
	out.Reset()
	code, errOut = runFix(home, &out, nil, "--profile", path, "--yes")
	if code != 0 || errOut != "" || !strings.Contains(out.String(), "persisted value verified") {
		t.Fatal(code, errOut, out.String())
	}
	match := regexp.MustCompile(`Recovery ID: ([a-f0-9]{32})`).FindStringSubmatch(out.String())
	if len(match) != 2 {
		t.Fatal("missing recovery ID")
	}
	id := match[1]
	after, _ := os.ReadFile(path)
	if bytes.Equal(after, before) {
		t.Fatal("apply did not repair")
	}
	out.Reset()
	code, errOut = runFix(home, &out, nil, "--list")
	if code != 0 || errOut != "" || !strings.Contains(out.String(), id) || !strings.Contains(out.String(), "applied") {
		t.Fatal(code, errOut, out.String())
	}
	logBefore, _ := os.ReadFile(filepath.Join(home, ".envdoctor", "fixes.log"))
	out.Reset()
	code, errOut = runFix(home, &out, nil, "--undo", id)
	if code != 0 || errOut != "" {
		t.Fatal(code, errOut)
	}
	logAfter, _ := os.ReadFile(filepath.Join(home, ".envdoctor", "fixes.log"))
	if !bytes.Equal(logAfter, logBefore) {
		t.Fatal("undo preview changed journal")
	}
	if current, _ := os.ReadFile(path); !bytes.Equal(current, after) {
		t.Fatal("undo preview changed profile")
	}
	out.Reset()
	code, errOut = runFix(home, &out, nil, "--undo", id, "--yes")
	if code != 0 || errOut != "" {
		t.Fatal(code, errOut, out.String())
	}
	if current, _ := os.ReadFile(path); !bytes.Equal(current, before) {
		t.Fatal("undo did not restore profile")
	}
}

type elevationRule struct{}

func (elevationRule) ID() string           { return "ENV003" }
func (elevationRule) Components() []string { return []string{"path"} }
func (elevationRule) Evaluate(collector.Snapshot) []diagnostic.Finding {
	return []diagnostic.Finding{{RuleID: "ENV003", Component: "path", Severity: diagnostic.SeverityWarning, Title: "synthetic elevated advice", Detected: []string{"synthetic evidence"}, Fix: &diagnostic.Fix{Summary: "manual only", Automatic: true, RequiresElevation: true, Reversible: true, Commands: []string{"sudoedit -- /etc/profile"}}}}
}

func TestM5ElevationAndOtherRulesRemainManualUnderYes(t *testing.T) {
	home, path, before := fixFixture(t)
	var out bytes.Buffer
	code, errOut := runFix(home, &out, diagnostic.NewEngine(elevationRule{}), "--profile", path, "--yes")
	if code != cli.ExitWarning || errOut != "" || !strings.Contains(out.String(), "sudoedit") {
		t.Fatal(code, errOut, out.String())
	}
	if current, _ := os.ReadFile(path); !bytes.Equal(current, before) {
		t.Fatal("executed elevated action")
	}
	if _, err := os.Stat(filepath.Join(home, ".envdoctor")); !os.IsNotExist(err) {
		t.Fatal("manual advice created state", err)
	}
	out.Reset()
	code, errOut = runFix(home, &out, nil, "--rule", "ENV010", "--yes")
	if code != cli.ExitWarning || errOut != "" || !strings.Contains(out.String(), "manual instructions only") {
		t.Fatal(code, errOut, out.String())
	}
}

func TestM5FixInvalidOptionsFailBeforeTargetIO(t *testing.T) {
	for _, flags := range [][]string{{"--list", "--yes"}, {"--undo", "bad"}, {"--resume", ""}, {"--rule", "ENV999"}, {"--profile", ""}, {"--list", "--profile", "file"}, {"--fixture-dir", "fixture", "--yes"}, {"--from-bundle", "bundle", "--yes"}} {
		looked := false
		var out, stderr bytes.Buffer
		app := cli.App{Stdout: &out, Stderr: &stderr, HomeDir: func() (string, error) { looked = true; return "", nil }, Context: context.Background()}
		code := cli.Main(append([]string{"envdoctor", "fix"}, flags...), app)
		// Main's existing error redaction can look up home. No fix target/state
		// path is supplied here, and all options must remain usage errors.
		if code != cli.ExitUsage || out.Len() != 0 {
			t.Fatal(flags, code, stderr.String(), looked)
		}
	}
}
