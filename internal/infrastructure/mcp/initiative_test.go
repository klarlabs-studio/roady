package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

func TestInitiativeTool(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("LOCALAPPDATA", data)
	s := setupCoordinatorTestServer(t)
	call := func(a InitiativeArgs) string {
		t.Helper()
		res, err := s.handleInitiative(context.Background(), a)
		if err != nil {
			t.Fatalf("%+v: %v", a, err)
		}
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	text := func(s string) *string { return &s }
	var project struct{ ID string }
	res, err := s.handleProject(context.Background(), ProjectArgs{Action: "add", Name: text("Release"), Status: text("planned")})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(res)
	if err := json.Unmarshal(raw, &project); err != nil || !planning.IsProjectID(project.ID) {
		t.Fatalf("project = %s", raw)
	}

	var made struct{ ID string }
	out := call(InitiativeArgs{Action: "add", Name: text("Across"), Status: text("active")})
	if err := json.Unmarshal([]byte(out), &made); err != nil || !planning.IsInitiativeID(made.ID) {
		t.Fatalf("add = %s", out)
	}
	call(InitiativeArgs{Action: "edit", InitiativeID: made.ID, AddProject: project.ID})
	log := filepath.Join(s.root, ".roady", "events.jsonl")
	before, err := os.ReadFile(log) // #nosec G304 -- the test's own file
	if err != nil {
		t.Fatal(err)
	}
	out = call(InitiativeArgs{Action: "update", InitiativeID: made.ID, Health: "at-risk", Text: "Behind.", Agent: "helper", SessionID: "s-1"})
	if !strings.Contains(out, `"agent":"helper"`) || !strings.Contains(out, `"session_id":"s-1"`) {
		t.Errorf("update = %s", out)
	}
	if out := call(InitiativeArgs{Action: "show", InitiativeID: made.ID}); !strings.Contains(out, "Behind.") || !strings.Contains(out, "Release") {
		t.Errorf("show = %s", out)
	}
	if out := call(InitiativeArgs{Action: "list"}); !strings.Contains(out, made.ID) {
		t.Errorf("list = %s", out)
	}
	call(InitiativeArgs{Action: "edit", InitiativeID: made.ID, RemoveProject: project.ID})
	after, err := os.ReadFile(log) // #nosec G304 -- the test's own file
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("the repository's log changed:\n%s", after[len(before):])
	}
}
