package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
)

// A long inbox comes in pages, and without the descriptions unless asked for.
func TestTriageListIsPaged(t *testing.T) {
	server := setupCoordinatorTestServer(t)
	var tasks []application.CaptureTask
	for i := range 60 {
		title, text := fmt.Sprintf("New %02d", i), strings.Repeat("long text ", 100)
		tasks = append(tasks, application.CaptureTask{ID: fmt.Sprintf("new-%02d", i), Title: &title, Description: &text})
	}
	if _, err := server.handleCapture(t.Context(), CaptureArgs{Tasks: tasks}); err != nil {
		t.Fatal(err)
	}
	list := func(a TriageArgs) (text string, page triagePage) {
		t.Helper()
		res, err := server.handleTriage(t.Context(), a)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			t.Fatal(err)
		}
		return string(raw), page
	}
	text, page := list(TriageArgs{})
	if len(page.Tasks) != defaultTaskLimit || page.Total != 60 || !page.HasMore || strings.Contains(text, "long text") {
		t.Errorf("%d of %d, more %v, %d bytes", len(page.Tasks), page.Total, page.HasMore, len(text))
	}
	if _, page = list(TriageArgs{Offset: 50}); len(page.Tasks) != 10 || page.HasMore {
		t.Errorf("second page: %d, more %v", len(page.Tasks), page.HasMore)
	}
	if text, page = list(TriageArgs{Limit: 2, Detail: true}); len(page.Tasks) != 2 || !strings.Contains(text, "long text") {
		t.Errorf("two with details: %d", len(page.Tasks))
	}
	if _, page = list(TriageArgs{Offset: 99}); len(page.Tasks) != 0 || page.Total != 60 {
		t.Errorf("past the end: %+v", page)
	}
}
