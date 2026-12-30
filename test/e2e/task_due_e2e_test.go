package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestTaskDueDatesCLI(t *testing.T) {
	bin := roadyBinary(t)
	dir := pendingPlanProject(t, bin)
	run := func(want string, args ...string) string {
		t.Helper()
		args, id := named(args)
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), id...)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), want) {
			t.Fatalf("roady %v: want %q, got %s (%v)", args, want, out, err)
		}
		return string(out)
	}

	run("Captured", "add", "Submit paperwork", "--id", "paperwork", "--due", "2000-01-01", "-p", "low", "--label", "maintenance", "--accept")
	run("due 2000-01-01 (overdue)", "task", "list", "--due", "overdue")
	run("due 2000-01-01 (overdue)", "status", "--due", "overdue")
	run("due 2000-01-01 (overdue)", "query", "What's overdue?")
	run("due 2000-01-01 (overdue)", "next", "--sort-due")
	run("Would apply", "edit", "paperwork", "--due", "2099-12-31T12:30:00+05:30", "--dry-run")
	run("due 2000-01-01 (overdue)", "task", "list", "--due", "overdue")
	run("Captured", "edit", "paperwork", "--due", "2099-12-31T12:30:00+05:30")
	run("No changes", "edit", "paperwork", "--due", "2099-12-31T12:30:00+05:30")
	run("due 2099-12-31T12:30:00+05:30 (upcoming)", "task", "list", "--due", "upcoming")
	run("due date", "task", "history", "paperwork")
	run("Captured", "edit", "paperwork", "--due=")
	run("Tasks (all): 2", "task", "list")
	run("Tasks (all): 0", "task", "list", "--due", "upcoming")
}

func TestTaskDueDatesMCP(t *testing.T) {
	bin := roadyBinary(t)
	dir := pendingPlanProject(t, bin)
	srv := startMCP(t, bin, dir)
	id := 0
	call := func(tool string, args map[string]any) string {
		t.Helper()
		id++
		srv.send(t, map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{
			"name": tool, "arguments": args, "_meta": map[string]any{
				"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
				"io.modelcontextprotocol/clientInfo":         map[string]string{"name": "e2e", "version": "0"},
				"io.modelcontextprotocol/clientCapabilities": map[string]any{},
			},
		}})
		raw := srv.read(t)
		var message struct {
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(raw, &message); err != nil || message.Error != nil || len(message.Result) == 0 {
			t.Fatalf("%s: %s (%v)", tool, raw, err)
		}
		return string(message.Result)
	}
	set := func(tasks ...map[string]string) string {
		t.Helper()
		return call("roady_capture", map[string]any{"tasks": tasks})
	}
	list := func(due string) string {
		t.Helper()
		return call("roady_task", map[string]any{"action": "list", "status": "all", "due": due, "sort_due": true})
	}

	if result := set(map[string]string{"id": "paperwork", "title": "Submit paperwork", "due_date": "2099-12-31T12:30:00+05:30"}); !strings.Contains(result, "task:paperwork") {
		t.Fatal(result)
	}
	if result := list("upcoming"); !strings.Contains(result, "2099-12-31T12:30:00+05:30") || strings.Contains(result, "Write the changelog") {
		t.Fatalf("deadline listing: %s", result)
	}
	bad := set(
		map[string]string{"id": "paperwork", "due_date": "2000-01-01"},
		map[string]string{"id": "invalid", "title": "Invalid date", "due_date": "2099-02-29"},
	)
	if !strings.Contains(bad, "invalid due_date") {
		t.Fatalf("invalid capture accepted: %s", bad)
	}
	if result := list(""); !strings.Contains(result, "2099-12-31T12:30:00+05:30") ||
		!strings.Contains(result, "Write the changelog") || strings.Contains(result, "Invalid date") {
		t.Fatalf("invalid capture changed the plan: %s", result)
	}
	set(map[string]string{"id": "paperwork", "due_date": ""})
	if result := list(""); !strings.Contains(result, "Submit paperwork") || strings.Contains(result, "2099-12-31") {
		t.Fatalf("cleared deadline still present: %s", result)
	}
}
