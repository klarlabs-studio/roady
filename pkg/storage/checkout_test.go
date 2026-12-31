package storage_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

func TestRemoteKey(t *testing.T) {
	const same = "example.com/acme/app"
	for address, want := range map[string]string{
		"git@example.com:acme/app.git":                    same,
		"ssh://git@example.com/acme/app":                  same,
		"ssh://git@example.com:22/acme/app.git":           same,
		"https://example.com/acme/app.git":                same,
		"https://EXAMPLE.com:443/acme/app/":               same,
		"git://example.com/acme/app.git":                  same,
		"example.com:acme/app":                            same,
		"https://user:s3cret@example.com/acme/app.git":    same,
		"https://ghp_s3cret@example.com/acme/app":         same,
		"https://example.com/acme/app.git?token=s3cret#x": same,
		"ssh://git@example.com:2222/acme/app.git":         "example.com:2222/acme/app",
		"https://example.com/Acme/App":                    "example.com/Acme/App",
		"/srv/git/app.git":                                "/srv/git/app.git",
		"file:///srv/git/app.git":                         "/srv/git/app.git",
		"../app.git":                                      "",
		"":                                                "",
	} {
		got, err := storage.RemoteKey(address)
		if err != nil || got != want {
			t.Errorf("RemoteKey(%q) = %q, %v; want %q", address, got, err, want)
		}
	}
}

// An address that cannot be told apart from its secret is refused, and no
// error repeats it.
func TestRemoteKeyNeverRepeatsASecret(t *testing.T) {
	for _, address := range []string{
		"https://user:s3cret/x@example.com/acme/app",
		"https://user:s3cret@@example.com/a@b",
		"user:s3cret@example.com:acme/app",
		"https://exa mple.com/s3cret",
		"https://example.com:s3cret/acme",
	} {
		key, err := storage.RemoteKey(address)
		if strings.Contains(key, "s3cret") || (err != nil && strings.Contains(err.Error(), "s3cret")) {
			t.Errorf("RemoteKey(%q) = %q, %v: shows the secret", address, key, err)
		}
	}
}

// planned is a checkout with one project, which the tests then damage.
func planned(t *testing.T, origin string) string {
	t.Helper()
	repo := clone(t, origin)
	if err := repo.SavePlan(&planning.Plan{ID: "p", SpecID: "p"}); err != nil {
		t.Fatal(err)
	}
	c := planning.NewProjectCatalog()
	c.Projects["project-0000000a"] = planning.Project{Name: "Release\x1b[31m one", Status: "planned"}
	if err := repo.SaveProjects(c); err != nil {
		t.Fatal(err)
	}
	return repo.Root()
}

func TestReadCheckout(t *testing.T) {
	root := planned(t, "https://user:s3cret@example.com/acme/app.git")
	co, err := storage.ReadCheckout(root)
	if err != nil {
		t.Fatal(err)
	}
	if co.Remote() != "example.com/acme/app" {
		t.Errorf("remote = %q", co.Remote())
	}
	c, err := co.LoadProjects()
	if err != nil || len(c.Projects) != 1 {
		t.Fatalf("projects = %v, %v", c, err)
	}
}

func TestReadCheckoutRefuses(t *testing.T) {
	roady := func(root, name string) string { return filepath.Join(root, ".roady", name) }
	secret := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(secret, []byte("do not read"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, damage := range map[string]func(root string) error{
		"damaged plan": func(root string) error { return os.WriteFile(roady(root, "plan.json"), []byte("{"), 0o600) },
		"too large": func(root string) error {
			return os.Truncate(roady(root, "plan.json"), 1<<30)
		},
		"linked file": func(root string) error {
			if err := os.Remove(roady(root, "plan.json")); err != nil {
				return err
			}
			return os.Symlink(secret, roady(root, "plan.json"))
		},
		"linked plan directory": func(root string) error {
			moved := root + "-moved"
			if err := os.Rename(filepath.Join(root, ".roady"), moved); err != nil {
				return err
			}
			return os.Symlink(moved, filepath.Join(root, ".roady"))
		},
		"damaged log": func(root string) error {
			return os.WriteFile(roady(root, "events.jsonl"), []byte("not json\n"), 0o600)
		},
		"no plan directory": func(root string) error { return os.RemoveAll(filepath.Join(root, ".roady")) },
		"gone":              os.RemoveAll,
	} {
		t.Run(name, func(t *testing.T) {
			if runtime.GOOS == "windows" && strings.HasPrefix(name, "linked") {
				t.Skip("links need rights on Windows")
			}
			root := planned(t, "")
			if err := damage(root); err != nil {
				t.Fatal(err)
			}
			_, err := storage.ReadCheckout(root)
			if err == nil {
				t.Fatal("read it")
			}
			if strings.Contains(err.Error(), "do not read") {
				t.Errorf("error shows the file: %v", err)
			}
		})
	}
}

func TestInitiativeStore(t *testing.T) {
	dir := dataDir(t)
	store, err := storage.NewInitiativeStore()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "initiatives.json")
	if got, err := store.Load(); err != nil || len(got.Initiatives) != 0 {
		t.Fatalf("empty load = %v, %v", got, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("reading made the store")
	}
	add := func(c *planning.Initiatives) error {
		c.Initiatives["initiative-0000000a"] = planning.Initiative{Name: "One", Status: "active"}
		return nil
	}
	if err := store.Change(add); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Load(); err != nil || got.Initiatives["initiative-0000000a"].Name != "One" {
		t.Fatalf("load = %v, %v", got, err)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %v, %v", info.Mode(), err)
		}
		if err := os.Chmod(file, 0o644); err != nil { // #nosec G302 -- the case under test
			t.Fatal(err)
		}
		if _, err := store.Load(); err == nil {
			t.Error("read a store others can read")
		}
		if err := os.Chmod(file, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if ignore, err := os.ReadFile(filepath.Join(dir, ".gitignore")); err != nil || string(ignore) != "*\n" {
		t.Errorf("gitignore = %q, %v", ignore, err)
	}
	// What a newer roady wrote is not rewritten.
	for name, content := range map[string]string{
		"newer format":  `{"format":2,"initiatives":{}}`,
		"unknown field": `{"format":1,"initiatives":{},"reminders":[]}`,
		"damaged":       `{`,
	} {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Load(); err == nil {
			t.Errorf("%s: loaded", name)
		}
		if err := store.Change(add); err == nil {
			t.Errorf("%s: changed", name)
		}
		if after, _ := os.ReadFile(file); string(after) != content {
			t.Errorf("%s: rewritten to %s", name, after)
		}
	}
}
