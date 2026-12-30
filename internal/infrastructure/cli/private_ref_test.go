package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThePublicPlanTakesNoPrivateID(t *testing.T) {
	randomIDs(t)
	dir := privateProject(t)
	doc := filepath.Join(t.TempDir(), "doc.yaml")
	if err := os.WriteFile(doc, []byte("tasks:\n  - {id: private-0a1b2c3d, title: Sealed one}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"capture", doc},
		{"add", "Sealed two", "--after", "private-0a1b2c3d"},
		{"add", "Sealed three", "--id", "private-0a1b2c3d"},
		{"split", "private-0a1b2c3d", "Sealed four", "Sealed five"},
	} {
		if out, err := roady(t, args...); err == nil {
			t.Errorf("%v was not refused:\n%s", args, out)
		}
	}
	for _, name := range []string{"plan.json", "tasks.json", "events.jsonl", "state.json"} {
		data, err := os.ReadFile(filepath.Join(dir, ".roady", name))
		if err == nil && strings.Contains(string(data), "Sealed") {
			t.Errorf("%s holds the words:\n%s", name, data)
		}
	}
}
