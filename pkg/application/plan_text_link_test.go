package application_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/application"
)

func TestAPlanIsNotSavedThroughALink(t *testing.T) {
	const text = "# Ship it\n\n1. Look\n"
	for name, place := range map[string]func(root, outside string) error{
		"the file": func(root, outside string) error {
			dir := filepath.Join(root, ".roady", "plans")
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(outside, "other"), filepath.Join(dir, "ship-it.md"))
		},
		"the folder": func(root, outside string) error {
			if err := os.Mkdir(filepath.Join(root, ".roady"), 0o750); err != nil {
				return err
			}
			return os.Symlink(outside, filepath.Join(root, ".roady", "plans"))
		},
	} {
		root, outside := t.TempDir(), t.TempDir()
		if err := place(root, outside); err != nil {
			t.Skip("no links here:", err)
		}
		if path, err := application.SavePlanText(root, text); err == nil {
			t.Errorf("%s: saved to %s", name, path)
		}
		if made, _ := os.ReadDir(outside); len(made) > 0 {
			t.Errorf("%s: made %v", name, made)
		}
	}
	root := t.TempDir()
	plans := filepath.Join(root, ".roady", "plans")
	if err := os.MkdirAll(plans, 0o750); err != nil {
		t.Fatal(err)
	}
	policy, link := filepath.Join(root, ".roady", "policy.yaml"), filepath.Join(plans, "ship-it.md")
	if err := os.WriteFile(policy, []byte("max_wip: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "policy.yaml"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := application.SavePlanText(root, text); err == nil {
		t.Error("saved in place of the policy")
	}
	if raw, err := os.ReadFile(policy); string(raw) != "max_wip: 1\n" { // #nosec G304 -- the test's own file
		t.Errorf("the policy is %q %v", raw, err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	path, err := application.SavePlanText(root, text)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, ".roady", "plans", "ship-it.md"); path != want {
		t.Errorf("saved to %s, want %s", path, want)
	}
}
