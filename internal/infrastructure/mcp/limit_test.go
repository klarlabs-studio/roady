package mcp

import (
	"context"
	"encoding/json"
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
