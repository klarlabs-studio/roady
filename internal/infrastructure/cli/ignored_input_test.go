package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

const oneTask = "tasks:\n  - id: task-a\n    title: From the file\n"

func captureProject(t *testing.T) {
	t.Helper()
	_, cleanup := withPlainTempDir(t)
	t.Cleanup(cleanup)
	t.Setenv("ROADY_USER", "tester")
	if _, err := runRoady(t, "", "init", "input"); err != nil {
		t.Fatalf("init: %v", err)
	}
}

// runCaptureOn runs capture on a stdin nothing closes, as an agent's shell
// leaves it. A call that still waits after five seconds counts as hanging.
func runCaptureOn(t *testing.T, stdin io.Reader, args ...string) error {
	t.Helper()
	captureDryRun, captureJSON, captureFile, captureNotes = false, false, "", nil
	done := make(chan error, 1)
	RootCmd.SetIn(stdin)
	RootCmd.SetArgs(append([]string{"capture"}, args...))
	t.Cleanup(func() { RootCmd.SetIn(nil) })
	go func() { done <- RootCmd.Execute() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("capture waits for input that never comes")
		return nil
	}
}

func openPipe(t *testing.T) (io.Reader, *io.PipeWriter) {
	t.Helper()
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close() })
	return r, w
}

func shortStdinWait(t *testing.T, d time.Duration) {
	t.Helper()
	old := stdinPatience
	stdinPatience = d
	t.Cleanup(func() { stdinPatience = old })
}

func TestCaptureReadsTheFileItIsGiven(t *testing.T) {
	captureProject(t)
	if err := os.WriteFile("plan.yaml", []byte(oneTask), 0o600); err != nil {
		t.Fatal(err)
	}
	in, _ := openPipe(t)
	if err := runCaptureOn(t, in, "plan.yaml"); err != nil {
		t.Fatalf("capture plan.yaml: %v", err)
	}
	plan, err := os.ReadFile(filepath.Join(".roady", "plan.json"))
	if err != nil || !strings.Contains(string(plan), "From the file") {
		t.Fatalf("the file's task is not in the plan: %v\n%s", err, plan)
	}
}

func TestCaptureRefusesTwoSources(t *testing.T) {
	captureProject(t)
	in, _ := openPipe(t)
	for _, args := range [][]string{
		{"a.yaml", "b.yaml"},
		{"a.yaml", "--file", "b.yaml"},
		{"a.md", "--from-notes", "b.md"},
	} {
		if err := runCaptureOn(t, in, args...); err == nil || strings.Contains(err.Error(), "no such file") {
			t.Errorf("capture %v: want a refusal naming the arguments, got %v", args, err)
		}
	}
}

func TestCaptureGivesUpOnAStdinThatStaysSilent(t *testing.T) {
	captureProject(t)
	shortStdinWait(t, 50*time.Millisecond)
	in, _ := openPipe(t)
	err := runCaptureOn(t, in)
	if err == nil || !strings.Contains(err.Error(), "roady capture FILE") {
		t.Fatalf("want an error that names the call with a file, got %v", err)
	}
}

func TestCaptureDoesNotWaitForATerminal(t *testing.T) {
	captureProject(t)
	old := stdinIsTTY
	stdinIsTTY = func() bool { return true }
	t.Cleanup(func() { stdinIsTTY = old })
	err := runCaptureOn(t, os.Stdin)
	if err == nil || !strings.Contains(err.Error(), "roady capture FILE") {
		t.Fatalf("want an error that names the call with a file, got %v", err)
	}
}

// Once the first byte is there the document may take as long as it takes, and
// "-" asks for stdin by name, so it waits without a limit.
func TestCaptureWaitsForASlowWriter(t *testing.T) {
	for name, tc := range map[string]struct {
		args        []string
		first, rest time.Duration
	}{
		"slow after the first byte": {nil, 0, 300 * time.Millisecond},
		"slow start with a dash":    {[]string{"-"}, 300 * time.Millisecond, 0},
		"slow start with --file -":  {[]string{"--file", "-"}, 300 * time.Millisecond, 0},
	} {
		t.Run(name, func(t *testing.T) {
			captureProject(t)
			shortStdinWait(t, 100*time.Millisecond)
			in, w := openPipe(t)
			go func() {
				time.Sleep(tc.first)
				_, _ = io.WriteString(w, oneTask[:5])
				time.Sleep(tc.rest)
				_, _ = io.WriteString(w, oneTask[5:])
				_ = w.Close()
			}()
			if err := runCaptureOn(t, in, tc.args...); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// cobra hands a command without an Args rule whatever was typed, and the
// command drops it: `roady capture plan.yaml` waited on stdin without a word.
func TestEveryCommandSaysWhichArgumentsItTakes(t *testing.T) {
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		// cobra's own help command reads its arguments without declaring them.
		if c.Runnable() && c.Args == nil && c.Name() != "help" {
			t.Errorf("%s has no Args rule, so it ignores stray arguments", c.CommandPath())
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(RootCmd)
}

func TestMisspeltFilterValuesAreRefused(t *testing.T) {
	captureProject(t)
	t.Cleanup(func() {
		statusFilter, priorityFilter = "", ""
		_ = driftDetectCmd.Flags().Set("output", "text")
	})
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"status", "--status", "pendign"}, "in_progress"},
		{[]string{"status", "--status", "pending,pendign"}, "pendign"},
		{[]string{"status", "--status", "", "--priority", "urgent"}, "medium"},
		{[]string{"drift", "detect", "--output", "yaml"}, "json"},
	} {
		if _, err := runRoady(t, "", tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: want a refusal naming %q, got %v", tc.args, tc.want, err)
		}
	}
}

// failsOnce reports an error on the first read and stays silent afterwards.
type failsOnce struct{ read bool }

func (f *failsOnce) Read([]byte) (int, error) {
	if f.read {
		select {}
	}
	f.read = true
	return 0, errors.New("stdin is broken")
}

func TestCaptureReportsAStdinThatFails(t *testing.T) {
	captureProject(t)
	if err := runCaptureOn(t, &failsOnce{}); err == nil || !strings.Contains(err.Error(), "stdin is broken") {
		t.Fatalf("want the read error, got %v", err)
	}
}
