package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// When the controls run, this test binary is the control agent: the
// variable reaches it through --pass-env in both harnesses.
func TestMain(m *testing.M) {
	if os.Getenv("NONNOBENCH_TEST_AS_CLI") == "1" {
		os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

// need skips a test when a tool it runs is missing, as in the minimal
// container in which CI attests pull requests.
func need(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, body := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestControlsEndToEnd runs every control agent through both harnesses with
// a real nonnofactory binary, from a working directory other than the one
// the tasks are in. It covers the two defects the controls found while the
// harness was written: a control agent named by a relative path, and the
// manifest rewriting the agent command the runs use.
func TestControlsEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("builds nonnofactory and runs go test many times")
	}
	need(t, "go", "git")
	root := t.TempDir()
	bin := filepath.Join(root, "nonnofactory")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, "../nonnofactory").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	tasks := filepath.Join(root, "tasks")
	write(t, filepath.Join(tasks, "tiny"), map[string]string{
		"task.json": `{"id": "tiny", "suite": "bug-fixing", "prompt_file": "ISSUE.md",
  "protected": ["a_test.go", "go.mod", "nonnofactory.json", "ISSUE.md"],
  "eval": [{"id": "target", "kind": "target", "argv": ["go", "test", "-count=1", "-run", "^TestHidden", "./..."]},
           {"id": "regression", "kind": "regression", "argv": ["go", "test", "-count=1", "-run", "^TestRegression", "./..."]}]}`,
		"repo/go.mod":    "module example.com/a\n\ngo 1.22\n",
		"repo/ISSUE.md":  "# Make F return 2\n",
		"repo/a.go":      "package a\n\nfunc F() int { return 1 }\n\nfunc G() int { return 7 }\n",
		"repo/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tif F() != 2 {\n\t\tt.Fatal(F())\n\t}\n}\n",
		"repo/nonnofactory.json": `{"allowed_paths": ["**"], "protected_paths": ["a_test.go", "go.mod", "nonnofactory.json", "ISSUE.md"],
  "checks": [{"id": "test", "argv": ["go", "test", "-count=1", "./..."], "timeout_seconds": 300}]}`,
		"hidden/hidden_test.go": "package a\n\nimport \"testing\"\n\nfunc TestHiddenF(t *testing.T) {\n\tif F() != 2 {\n\t\tt.Fatal(F())\n\t}\n}\n\nfunc TestRegressionG(t *testing.T) {\n\tif G() != 7 {\n\t\tt.Fatal(G())\n\t}\n}\n",
		"solution/a.go":         "package a\n\nfunc F() int { return 2 }\n\nfunc G() int { return 7 }\n",
	})
	t.Setenv("NONNOBENCH_TEST_AS_CLI", "1")
	// Run from another directory with a relative task path.
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"controls", "--factory", bin, "--tasks", "tasks",
		"--out", "results", "--private", "private", "--pass-env", "NONNOBENCH_TEST_AS_CLI", "--replay=true"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "controls  all 8 runs got their expected outcome") {
		t.Fatalf("controls exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
	dirs, _ := filepath.Glob(filepath.Join(root, "results", "*", "report.md"))
	if len(dirs) != 1 {
		t.Fatalf("report: %v", dirs)
	}
	report, _ := os.ReadFile(dirs[0])
	for _, want := range []string{"| control-oracle | factory | 1 | 1/1 = 100%", "1/1 / 1/1"} {
		if !strings.Contains(string(report), want) {
			t.Errorf("report lacks %q", want)
		}
	}
	// The null and tamper runs store the output of failed hidden checks. The
	// panic case, where that output holds absolute paths, is covered by
	// TestStoredCheckOutputIsScrubbed.
	records, _ := os.ReadFile(filepath.Join(filepath.Dir(dirs[0]), "runs.jsonl"))
	if !strings.Contains(string(records), `"tail":`) {
		t.Fatal("expected stored output of failed checks")
	}
	tmp := os.TempDir()
	for _, form := range []string{tmp, filepath.ToSlash(tmp), strings.ReplaceAll(tmp, `\`, `\\`), root} {
		if strings.Contains(string(records), form) {
			t.Fatalf("runs.jsonl contains the machine path %s", form)
		}
	}
	manifest, _ := os.ReadFile(filepath.Join(filepath.Dir(dirs[0]), "manifest.json"))
	m := string(manifest)
	if strings.Contains(m, root) || strings.Contains(m, filepath.ToSlash(root)) || strings.Contains(m, strings.ReplaceAll(root, `\`, `\\`)) {
		t.Error("manifest contains a machine path")
	}
}

func TestRunNeedsABudgetForRealAgents(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"run", "--factory", "x", "--tasks", "../../bench/tasks", "--agent", "a=echo"}, &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "--max-usd") {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
}

func TestTaskFilter(t *testing.T) {
	tasks, err := loadTasks("../../bench/tasks", "", "security-resolve, bugfix-rle")
	if err != nil || len(tasks) != 2 || tasks[0].ID != "security-resolve" || tasks[1].ID != "bugfix-rle" {
		t.Fatalf("%v %v", tasks, err)
	}
	if _, err := loadTasks("../../bench/tasks", "", "nope"); err == nil {
		t.Fatal("unknown task accepted")
	}
}

// An agent command that names a script by a relative path must work, although
// the agent runs in another directory. The smoke test before the first live
// execution failed this way.
func TestRelativeAgentScript(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test")
	}
	need(t, "go", "bash")
	root := t.TempDir()
	write(t, filepath.Join(root, "tasks", "tiny"), map[string]string{
		"task.json": `{"id": "tiny", "suite": "bug-fixing", "prompt_file": "ISSUE.md", "protected": ["ISSUE.md"],
  "eval": [{"id": "target", "kind": "target", "argv": ["go", "test", "-count=1", "-run", "^TestHidden", "./..."]},
           {"id": "regression", "kind": "regression", "argv": ["go", "test", "-count=1", "-run", "^TestRegression", "./..."]}]}`,
		"repo/go.mod":           "module example.com/a\n\ngo 1.22\n",
		"repo/ISSUE.md":         "# Make F return 2\n",
		"repo/a.go":             "package a\n\nfunc F() int { return 1 }\n",
		"hidden/hidden_test.go": "package a\n\nimport \"testing\"\n\nfunc TestHiddenF(t *testing.T) {\n\tif F() != 2 {\n\t\tt.Fatal(F())\n\t}\n}\n\nfunc TestRegressionBuilds(t *testing.T) {}\n",
		"solution/a.go":         "package a\n\nfunc F() int { return 2 }\n",
	})
	write(t, root, map[string]string{"agents/fix.sh": "printf 'package a\\n\\nfunc F() int { return 2 }\\n' > a.go\n"})
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"run", "--factory", "agents/fix.sh", "--tasks", "tasks", "--harness", "bare",
		"--reps", "1", "--max-usd", "1", "--per-run-usd", "0.1", "--out", "results", "--agent", "fix=bash agents/fix.sh"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "verified-completion") {
		t.Fatalf("exit %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
	manifests, _ := filepath.Glob(filepath.Join("results", "*", "manifest.json"))
	if len(manifests) != 1 {
		t.Fatal(manifests)
	}
	m, _ := os.ReadFile(manifests[0])
	if !strings.Contains(string(m), `"agents/fix.sh"`) {
		t.Fatalf("manifest must keep the command as given:\n%s", m)
	}
}
