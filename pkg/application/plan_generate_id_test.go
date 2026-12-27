package application_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// The spec is what has to change, so the message names it.
func TestGenerateNamesAFeatureWithoutAnID(t *testing.T) {
	root := t.TempDir()
	repo := storage.NewFilesystemRepository(root)
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	spec := "id: p\ntitle: P\nfeatures:\n  - title: Sign in\n    requirements:\n      - id: r\n        title: R\n"
	if err := os.WriteFile(filepath.Join(root, ".roady", "spec.yaml"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := application.NewPlanService(repo, application.NewAuditService(repo)).GeneratePlan(t.Context())
	if err == nil {
		t.Fatal("generated a task nothing decides about")
	}
	for _, want := range []string{"Sign in", "spec.yaml", "no id"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the message lacks %q: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "capture") {
		t.Errorf("a capture does not help here: %v", err)
	}
}
