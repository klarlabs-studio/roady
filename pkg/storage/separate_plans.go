package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// SeparatePlans finds the folders left by releases that supported multiple
// plans. It does not open them.
func (r *FilesystemRepository) SeparatePlans() ([]string, error) {
	return r.separatePlans(false)
}

func (r *FilesystemRepository) separatePlans(adopting bool) ([]string, error) {
	dir := filepath.Join(r.ProjectBase(), ProjectsDir)
	for _, path := range []string{r.ProjectBase(), dir} {
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			if adopting {
				return nil, notAdoptionDirectory(path)
			}
			return nil, nil
		}
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read separate plans: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func notAdoptionDirectory(path string) error {
	return fmt.Errorf("%s is not an ordinary directory", path)
}
