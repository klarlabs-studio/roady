package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The way of a task a person or an agent drives from the terminal: added,
// decided about, worked on.
func TestTriageCLI(t *testing.T) {
	bin := roadyBinary(t)
	dir := pendingPlanProject(t, bin) // its plan is not approved
	exe := func(args ...string) (string, error) {
		args, id := named(args)
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), id...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := exe(args...)
		if err != nil {
			t.Fatalf("roady %v: %s (%v)", args, out, err)
		}
		return out
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if out, err := exe(args...); err == nil || !strings.Contains(out, want) {
			t.Fatalf("roady %v: want a refusal naming %q, got %s (%v)", args, want, out, err)
		}
	}
	has := func(out string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Fatalf("want %q in:\n%s", w, out)
			}
		}
	}

	run("add", "Crash on start", "--id", "crash")
	has(run("triage"), "1 waiting", "crash", "needs a priority and a label of the group Type")
	has(run("status"), "- Triage:      1", "[triage")
	refused("roady triage accept crash", "task", "start", "crash")
	refused("a priority", "triage", "accept", "crash", "--label", "bug")
	run("triage", "accept", "crash", "-p", "high", "--label", "bug")
	has(run("task", "history", "crash"), "accepted")
	has(run("next"), "crash")
	run("task", "start", "crash")
	refused("stop it first", "triage", "decline", "crash", "--reason", "no")
	run("task", "complete", "crash")
	has(run("task", "list", "--status", "done"), "[done]", "crash")

	run("add", "Someday", "--id", "someday", "-p", "low", "--label", "feature", "--accept", "--backlog")
	if out := run("next"); strings.Contains(out, "start this next (`roady task start someday`)") {
		t.Fatalf("offered from the backlog:\n%s", out)
	}
	run("edit", "someday", "--todo")
	has(run("task", "list", "--status", "ready"), "someday")

	run("add", "Crash again", "--id", "crash-2", "--before", "someday")
	has(run("task", "blocked"), "someday")
	run("triage", "decline", "crash-2", "--reason", "the same as crash")
	has(run("task", "list", "--status", "ready"), "someday")
	has(run("task", "list", "--status", "canceled"), "crash-2")
	run("task", "reopen", "crash-2")
	run("triage", "snooze", "crash-2", "--until", "2999-01-01")
	has(run("triage"), "0 waiting", "1 snoozed")
	has(run("triage", "--snoozed"), "crash-2", "snoozed until 2999-01-01")
	refused("unknown command", "triage", "acept", "crash-2")

	var status struct {
		Plan struct {
			Counts map[string]int `json:"counts"`
			Tasks  []struct {
				ID, Status string
				Blocked    bool
			} `json:"tasks"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(run("status", "--json")), &status); err != nil {
		t.Fatal(err)
	}
	if c := status.Plan.Counts; c["triage"] != 1 || c["done"] != 1 || c["todo"] != 2 || c["awaiting_verification"] != 1 {
		t.Fatalf("counts %v", c)
	}
}

func TestTriageMCP(t *testing.T) {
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
		return string(srv.read(t))
	}
	want := func(out string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Fatalf("want %q in %s", w, out)
			}
		}
	}

	call("roady_capture", map[string]any{"tasks": []map[string]any{
		{"id": "crash", "title": "Crash on start"},
		{"id": "now", "title": "Now", "priority": "high", "labels": []string{"bug"}, "accept": true},
	}})
	want(call("roady_triage", map[string]any{}), "crash", "a priority")
	want(call("roady_task", map[string]any{"action": "start", "task_id": "crash"}), "in triage")
	want(call("roady_triage", map[string]any{"action": "accept", "task_id": "crash"}), "a priority and a label of the group Type")
	call("roady_triage", map[string]any{"action": "accept", "task_id": "crash", "priority": "low", "labels": []string{"bug"}, "agent": "triage-bot"})
	want(call("roady_plan", map[string]any{"action": "get"}), "triage-bot")
	for _, task := range []string{"crash", "now"} {
		call("roady_task", map[string]any{"action": "start", "task_id": task})
	}
	want(call("roady_task", map[string]any{"action": "list", "status": "in_progress"}), "crash", "now")
}
