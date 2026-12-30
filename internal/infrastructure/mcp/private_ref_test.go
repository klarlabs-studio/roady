package mcp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
)

func TestCaptureOverMCPRefusesAPrivateID(t *testing.T) {
	randomIDs(t)
	dir := t.TempDir()
	s, err := NewServer(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.handleInit(context.Background(), InitArgs{Name: "private"}); err != nil {
		t.Fatal(err)
	}
	title := "Sealed title"
	res, err := s.handleCapture(context.Background(), CaptureArgs{Tasks: []application.CaptureTask{{ID: "private-0a1b2c3d", Title: &title}}})
	assertToolError(t, res, err, "private task")
	plan, err := os.ReadFile(filepath.Join(dir, ".roady", "plan.json"))
	if err == nil && strings.Contains(string(plan), title) {
		t.Errorf("%s", plan)
	}
}
