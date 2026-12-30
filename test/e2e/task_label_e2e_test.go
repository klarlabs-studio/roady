package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestTaskLabelsCLI(t *testing.T) {
	bin := roadyBinary(t)
	dir := pendingPlanProject(t, bin)
	run := func(args ...string) string {
		t.Helper()
		args, id := named(args)
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), id...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("roady %v: %s (%v)", args, out, err)
		}
		return string(out)
	}
	has := func(out string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Fatalf("want %q in:\n%s", w, out)
			}
		}
	}

	refused := func(want string, args ...string) {
		t.Helper()
		args, id := named(args)
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), id...)
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), want) {
			t.Fatalf("roady %v: want a refusal naming %q, got %s (%v)", args, want, out, err)
		}
	}

	run("add", "Crash on start", "--id", "crash", "--label", "bug,P1", "--create-labels")
	run("label", "add", "needs info", "--description", "Waiting for the reporter")
	run("add", "Slow list", "--id", "slow", "--label", "bug", "--label", "Needs Info")
	refused("\"Bug\"", "add", "Typo", "--label", "bgu")
	refused("Security", "task", "list", "--label", "securty")
	refused("--snapshot", "status", "--snapshot", "--label", "bug")
	has(run("task", "list"), "Crash on start {Bug, P1}", "Slow list {Bug, needs info}")
	has(run("task", "list", "--label", "BUG"), "Tasks (all): 2")
	has(run("task", "list", "--label", "bug", "--label", "p1"), "Tasks (all): 1", "crash")
	has(run("task", "list", "--label", "bug", "--no-label", "p1"), "Tasks (all): 1", "slow")
	has(run("task", "list", "--status", "open", "--label", "bug"), "Tasks (open): 2")
	has(run("status", "--label", "p1"), "Filtered Tasks (1 matching)", "{Bug, P1}")
	has(run("status", "--no-label", "bug"), "Filtered Tasks (1 matching)")
	has(run("label", "list"), "Type", "Bug", "2 open", "Waiting for the reporter")
	has(run("task", "history", "crash"), "labels Bug, P1")

	run("edit", "slow", "--drop-label", "needs info", "--add-label", "P2", "--create-labels")
	has(run("task", "list", "--label", "p2"), "Slow list {Bug, P2}")
	has(run("edit", "slow", "--add-label", "p2"), "No changes")
	run("edit", "slow", "--add-label", "feature")
	has(run("task", "list", "--label", "p2"), "Slow list {Feature, P2}")
	run("label", "edit", "p2", "--name", "Later")
	has(run("task", "list", "--label", "later"), "Slow list {Feature, Later}")
	refused("1 task", "label", "remove", "later")
	run("edit", "slow", "--label", "")
	run("label", "remove", "later")
	has(run("task", "list", "--label", "bug"), "Tasks (all): 1")

	run("plan", "generate")
	has(run("task", "list", "--label", "p1"), "Crash on start {Bug, P1}")

	var listed []struct {
		ID     string
		Labels []string `json:"labels"`
	}
	if err := json.Unmarshal([]byte(run("task", "list", "--label", "p1", "--json")), &listed); err != nil ||
		len(listed) != 1 || strings.Join(listed[0].Labels, ",") != "Bug,P1" {
		t.Fatalf("task list --json: %+v (%v)", listed, err)
	}
	var defined struct {
		Groups []struct {
			Name string `json:"name"`
		} `json:"groups"`
		Labels []struct {
			Label string `json:"label"`
			Open  int    `json:"open"`
		} `json:"labels"`
	}
	if err := json.Unmarshal([]byte(run("label", "list", "--json")), &defined); err != nil ||
		len(defined.Groups) != 1 || len(defined.Labels) != 7 {
		t.Fatalf("label list --json: %+v (%v)", defined, err)
	}
	var status struct {
		Plan struct {
			Labels []struct {
				Label string `json:"label"`
			} `json:"labels"`
			Tasks []struct {
				Labels []string `json:"labels"`
			} `json:"tasks"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(run("status", "--label", "p1", "--json")), &status); err != nil ||
		len(status.Plan.Labels) != 2 || len(status.Plan.Tasks) != 1 || len(status.Plan.Tasks[0].Labels) != 2 {
		t.Fatalf("status --json: %+v (%v)", status, err)
	}
}

func TestTaskLabelsMCP(t *testing.T) {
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

	call("roady_capture", map[string]any{"tasks": []map[string]any{
		{"id": "crash", "title": "Crash on start", "labels": []string{"bug", "P1"}},
		{"id": "slow", "title": "Slow list", "labels": []string{"bug"}},
	}, "create_labels": true})
	call("roady_capture", map[string]any{"tasks": []map[string]any{{"id": "slow", "add_labels": []string{"P2"}}}, "create_labels": true})

	got := call("roady_task", map[string]any{"action": "list", "status": "open", "labels": []string{"BUG"}, "without_labels": []string{"p1"}})
	if !strings.Contains(got, "Slow list") || !strings.Contains(got, "P2") || strings.Contains(got, "Crash on start") {
		t.Fatalf("task list: %s", got)
	}
	got = call("roady_status", map[string]any{"labels": []string{"p1"}})
	if !strings.Contains(got, "Crash on start") || strings.Contains(got, "Slow list") {
		t.Fatalf("status: %s", got)
	}
	call("roady_label", map[string]any{"action": "add", "name": "Theme", "is_group": true})
	call("roady_label", map[string]any{"action": "add", "name": "Search", "group": "theme"})
	got = call("roady_label", map[string]any{"action": "list"})
	if !strings.Contains(got, "Search") || !strings.Contains(got, "Theme") || !strings.Contains(got, "open") {
		t.Fatalf("labels: %s", got)
	}
	got = call("roady_capture", map[string]any{"tasks": []map[string]any{{"id": "slow", "add_labels": []string{"serach"}}}})
	if !strings.Contains(got, "Search") || !strings.Contains(got, "rejected") {
		t.Fatalf("an unknown label was not refused: %s", got)
	}
}
