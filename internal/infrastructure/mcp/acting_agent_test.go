package mcp

import (
	"context"
	"slices"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// A call that names nobody is recorded as ROADY_USER, on every tool that
// records who acted; a name given with the call still wins.
func TestMCPRecordsRoadyUser(t *testing.T) {
	t.Setenv("ROADY_USER", "agent:roady")
	ctx := context.Background()
	server := setupCoordinatorTestServer(t)
	repo := storage.NewFilesystemRepository(server.root)
	plan, err := repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	id := plan.Tasks[0].ID
	ok := func(res any, err error) {
		t.Helper()
		if err != nil || isToolError(res) {
			t.Fatalf("%v %s", err, resultText(res))
		}
	}
	actors := func() []string {
		t.Helper()
		events, err := repo.LoadEvents()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range events {
			// "system" mirrors a move somebody else is recorded for.
			if e.Actor != "system" {
				out = append(out, e.Actor)
			}
		}
		return out
	}
	recordsOnly := func(who string, call func()) {
		t.Helper()
		before := len(actors())
		call()
		added := actors()[before:]
		if len(added) == 0 || slices.ContainsFunc(added, func(a string) bool { return a != who }) {
			t.Errorf("want %s, got %v", who, added)
		}
	}
	recordsOnly("agent:roady", func() { ok(server.handleTask(ctx, TaskArgs{Action: "start", TaskID: id})) })
	state, err := repo.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	if owner := state.TaskStates[id].Owner; owner != "agent:roady" {
		t.Errorf("owner %q", owner)
	}
	recordsOnly("agent:roady", func() { ok(server.handleTask(ctx, TaskArgs{Action: "complete", TaskID: id})) })
	recordsOnly("agent:roady", func() {
		ok(server.handleCapture(ctx, CaptureArgs{Tasks: []application.CaptureTask{{ID: "one-more", Title: ptr("One more")}}}))
		ok(server.handleLabel(ctx, LabelArgs{Action: "add", Name: "extra"}))
	})
	recordsOnly("codex", func() { ok(server.handleLabel(ctx, LabelArgs{Action: "add", Name: "other", Agent: "codex"})) })
}

func ptr(s string) *string { return &s }
