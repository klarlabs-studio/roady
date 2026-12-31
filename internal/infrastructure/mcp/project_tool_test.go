package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestProjectToolSharesTheCommandLinesRules(t *testing.T) {
	root := setupCoordinatorTestServer(t).root
	server, err := NewServer(root)
	if err != nil {
		t.Fatal(err)
	}
	call := func(args ProjectArgs) string {
		t.Helper()
		args.ProjectPath = root
		res, err := server.handleProject(context.Background(), args)
		if err != nil {
			t.Fatalf("%s: %v", args.Action, err)
		}
		data, err := json.Marshal(res)
		if err != nil {
			t.Fatalf("%s: %v", args.Action, err)
		}
		return string(data)
	}
	text := func(v string) *string { return &v }
	id := func(out string) string {
		t.Helper()
		var v struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil || v.ID == "" {
			t.Fatalf("no id in %s", out)
		}
		return v.ID
	}

	project := id(call(ProjectArgs{Action: "add", Name: text("Release"), Status: text("planned")}))
	call(ProjectArgs{Action: "edit", ProjectID: project, Target: text("2027-02-01")})
	milestone := id(call(ProjectArgs{Action: "milestones", MilestoneAction: "add", ProjectID: project, Name: text("Beta")}))
	call(ProjectArgs{Action: "milestones", MilestoneAction: "edit", MilestoneID: milestone, Target: text("2027-01-15")})
	if out := call(ProjectArgs{Action: "milestones", ProjectID: project}); !strings.Contains(out, "Beta") {
		t.Errorf("milestones = %s", out)
	}
	if out := call(ProjectArgs{Action: "list"}); !strings.Contains(out, `"update":null`) {
		t.Errorf("list = %s", out)
	}

	out := call(ProjectArgs{Action: "update", ProjectID: project, Health: "at-risk", Text: "Behind.",
		Agent: "planner", SessionID: "s-9"})
	for _, want := range []string{`"health":"at_risk"`, `"agent":"planner"`, `"session_id":"s-9"`, `"done":[]`} {
		if !strings.Contains(out, want) {
			t.Errorf("update lacks %s: %s", want, out)
		}
	}
	if out := call(ProjectArgs{Action: "show", ProjectID: project}); !strings.Contains(out, "Behind.") {
		t.Errorf("show = %s", out)
	}
	if out := call(ProjectArgs{Action: "update", ProjectID: project, Health: "great", Text: "x"}); !strings.Contains(out, "on-track") {
		t.Errorf("bad health = %s", out)
	}
	call(ProjectArgs{Action: "milestones", MilestoneAction: "remove", MilestoneID: milestone})
	if out := call(ProjectArgs{Action: "show", ProjectID: project}); !strings.Contains(out, `"milestones":[]`) {
		t.Errorf("removed milestone shown: %s", out)
	}
}
