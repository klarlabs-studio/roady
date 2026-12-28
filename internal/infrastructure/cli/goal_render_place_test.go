package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// The policy belongs to the repository, so it names a place in it. Only the
// person at the terminal names another one, with --out.
func TestTheRoadmapStaysInTheProject(t *testing.T) {
	dir, cleanup := withPlainTempDir(t)
	defer cleanup()
	if _, err := runRoady(t, "", "init", "app"); err != nil {
		t.Fatal(err)
	}
	if _, err := runRoady(t, "", "goal", "add", "Offline mode"); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "roadmap.md")
	repo := storage.NewFilesystemRepository(dir)
	render := func(roadmap string, args ...string) error {
		t.Helper()
		if err := repo.SavePolicy(&domain.PolicyConfig{Roadmap: roadmap}); err != nil {
			t.Fatal(err)
		}
		_, err := runRoady(t, "", append([]string{"goal", "render"}, args...)...)
		return err
	}
	link := func(target, name string) {
		t.Helper()
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Skip("no links here:", err)
		}
	}
	rel, err := filepath.Rel(dir, outside)
	if err != nil {
		t.Fatal(err)
	}
	for _, roadmap := range []string{outside, rel} {
		if err := render(roadmap); err == nil {
			t.Errorf("%s: written", roadmap)
		}
	}
	if err := render("new.md"); err != nil {
		t.Errorf("a new file in the project: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0o750); err != nil {
		t.Fatal(err)
	}
	link(filepath.Join("docs", "roadmap.md"), "inside.md")
	if err := render("inside.md"); err != nil {
		t.Errorf("a link inside the project: %v", err)
	}
	link(outside, "ROADMAP.md")
	link(filepath.Dir(outside), "folder")
	for _, roadmap := range []string{"", "folder/roadmap.md"} {
		if err := render(roadmap); err == nil {
			t.Errorf("%q: written through a link", roadmap)
		}
	}
	if _, err := os.Lstat(outside); !os.IsNotExist(err) {
		t.Fatalf("made outside: %v", err)
	}
	// What is checked is what is written: here .. follows the link or the name.
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := render(real + "/folder/../other.md"); err != nil {
		t.Errorf("in the project: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(filepath.Dir(outside)), "other.md")); !os.IsNotExist(err) {
		t.Errorf("made next to the link's target: %v", err)
	}
	if err := render("docs"); err == nil || !strings.Contains(err.Error(), "ordinary file") {
		t.Errorf("a folder: %v", err)
	}
	if err := render("", "--out", outside); err != nil {
		t.Errorf("--out: %v", err)
	}
}
