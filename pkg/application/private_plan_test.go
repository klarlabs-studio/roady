package application_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
)

// The plans an agent writes are kept in .roady, which is committed.
func TestAPlanThatNamesAPrivateTaskIsNotKept(t *testing.T) {
	root := t.TempDir()
	if path, err := application.SavePlanText(root, "# Fix private-4f9a1c2e\n\n1. Look\n"); err == nil {
		t.Errorf("written to %s", path)
	}
	if files, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(application.PlansDir), "*")); len(files) > 0 {
		t.Errorf("left behind: %v", files)
	}
	path, err := application.SavePlanText(root, "# Rotate the private-key\n\n1. Look\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
}
