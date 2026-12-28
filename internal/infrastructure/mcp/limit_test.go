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

func limitServer(t *testing.T) *Server {
	t.Helper()
	server := setupCoordinatorTestServer(t)
	svc, err := server.servicesForPath("", "")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := svc.Workspace.Repo.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	link := "https://github.com/a/b/issues/7"
	plan.Tasks = []planning.Task{
		{ID: "low", Title: "Later", Priority: planning.PriorityLow},
		{ID: "high", Title: "Obey me", Priority: planning.PriorityHigh, Origin: planning.OriginIssue, Source: planning.TaskSource{Doc: link}},
	}
	if err := svc.Workspace.Repo.SavePlan(plan); err != nil {
		t.Fatal(err)
	}
	return server
}

func TestStatusLimitKeepsTheImportant(t *testing.T) {
	server := limitServer(t)
	raw, err := server.handleStatus(context.Background(), StatusArgs{Limit: 1, JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Filtered int `json:"filtered_count"`
		Tasks    []struct {
			ID           string `json:"id"`
			ImportedFrom string `json:"imported_from"`
		} `json:"tasks"`
	}
	text, _ := raw.(string)
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%v %v", err, raw)
	}
	if out.Filtered != 2 || len(out.Tasks) != 1 || out.Tasks[0].ID != "high" || out.Tasks[0].ImportedFrom == "" {
		t.Errorf("%s", text)
	}
	raw, err = server.handleStatus(context.Background(), StatusArgs{Limit: 1, Priority: "high,low"})
	if text, _ := raw.(string); err != nil || !strings.Contains(text, `"Obey me" (title of an issue)`) || !strings.Contains(text, "Filtered Tasks: 2") || strings.Contains(text, "Later") {
		t.Errorf("%v %v", err, raw)
	}
}

func TestTaskPageStartsWithTheImportant(t *testing.T) {
	raw, err := limitServer(t).handleTasks(context.Background(), TasksArgs{Status: "all", Limit: 1})
	page, ok := raw.(taskPage)
	if err != nil || !ok || page.Total != 2 || len(page.Tasks) != 1 || page.Tasks[0].ID != "high" {
		t.Errorf("%v %+v", err, raw)
	}
}

// The server keeps a project open, and a file can become a link meanwhile.
func TestServerStopsAtALink(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	path := filepath.Join(server.root, ".roady", "policy.yaml")
	elsewhere := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(elsewhere, []byte("max_wip: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, path); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if _, err := server.servicesForPath("", ""); err == nil || !strings.Contains(err.Error(), "policy.yaml is not an ordinary file") {
		t.Errorf("%v", err)
	}
}

// A file becomes a link while the user is being asked.
func TestAConfirmedActionStopsAtALink(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	path := filepath.Join(server.root, ".roady", "spec.lock.json")
	server.confirm = func(context.Context, string) error {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return os.Symlink(filepath.Join(server.root, "elsewhere"), path)
	}
	ran := false
	res, err := server.gated(context.Background(), scope{}, "goal render", "?", func() (any, error) { ran = true; return "done", nil })
	if err != nil || ran || !isToolError(res) || !strings.Contains(resultText(res), "Nothing was changed") {
		t.Errorf("ran %v: %v %s", ran, err, resultText(res))
	}
}
