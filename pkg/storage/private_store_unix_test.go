//go:build !windows

package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/storage"
)

func TestALinkInTheStoreIsRefused(t *testing.T) {
	dataDir(t)
	repo := clone(t, "")
	addPrivate(t, repo, privateID)
	path := filepath.Join(create(t, repo).ProjectBase(), "plan.json")
	if err := errors.Join(os.Rename(path, path+".other"), os.Symlink("plan.json.other", path)); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.OpenPrivate(repo); err == nil || !strings.Contains(err.Error(), "not a file roady wrote") {
		t.Errorf("opened, or refused for its permissions: %v", err)
	}
}

// Reading a pipe waits for whoever writes to it, and writing hands over the
// private tasks.
func TestAPipeInTheStoreIsRefused(t *testing.T) {
	for _, name := range []string{"plan.json", "events.jsonl"} {
		dataDir(t)
		repo := clone(t, "")
		addPrivate(t, repo, privateID)
		path := filepath.Join(create(t, repo).ProjectBase(), name)
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := storage.OpenPrivate(repo); err == nil {
			t.Errorf("%s: opened", name)
		}
	}
}
