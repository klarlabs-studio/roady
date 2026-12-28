package storage_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/storage"
)

// project.json could not name such a folder, and its tasks would be lost.
// Only Linux allows the name.
func TestAFolderNameThatIsNotUTF8(t *testing.T) {
	dir := dataDir(t)
	nested := storage.NewFilesystemRepository(filepath.Join(clone(t, "").Root(), "a\xffb"))
	if err := nested.Initialize(); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.CreatePrivate(nested); err == nil {
		t.Error("created")
	}
	if private, err := storage.OpenPrivate(nested); private != nil || err != nil {
		t.Errorf("public work is disturbed: %v %v", private, err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("something was stored")
	}
}
