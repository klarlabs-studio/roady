package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// Initiatives are one file in the store of private tasks:
//
//	<data>/roady/private/initiatives.json
//
// Releases that do not know it look only at the directories beside it, and so
// keep it as it is. It takes the store's .gitignore.

const (
	initiativesFile   = "initiatives.json"
	initiativesFormat = 1
	initiativesLimit  = 32 << 20
)

type initiativesDocument struct {
	Format      int                            `json:"format"`
	Initiatives map[string]planning.Initiative `json:"initiatives"`
}

// InitiativeStore keeps a user's initiatives.
type InitiativeStore struct{ dir string }

// NewInitiativeStore locates the store. It makes nothing.
func NewInitiativeStore() (*InitiativeStore, error) {
	dir, err := privateDataDir()
	var none errNoPrivatePlace
	if errors.As(err, &none) {
		return nil, fmt.Errorf("no place for initiatives: %s", none.reason)
	}
	if err != nil {
		return nil, err
	}
	return &InitiativeStore{dir: dir}, nil
}

// Load reads the initiatives; none were ever made when there is no file.
func (s *InitiativeStore) Load() (*planning.Initiatives, error) {
	out := planning.NewInitiatives()
	path := filepath.Join(s.dir, initiativesFile)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the initiatives: %w", err)
	}
	// On Windows access follows from the user's profile.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("others can read the initiatives: `chmod go-rwx '%s'`", path)
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, fmt.Errorf("read the initiatives: %w", err)
	}
	defer func() { _ = root.Close() }()
	data, err := readSmallFile(root, initiativesFile, initiativesLimit)
	if err != nil {
		return nil, fmt.Errorf("read the initiatives: %w", err)
	}
	var head struct {
		Format int `json:"format"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if head.Format != initiativesFormat {
		return nil, fmt.Errorf("%s has format %d, and this roady reads %d: use a newer one", path, head.Format, initiativesFormat)
	}
	var doc initiativesDocument
	dec := json.NewDecoder(bytes.NewReader(data))
	// A field this release does not know would be lost by the next write.
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if doc.Initiatives != nil {
		out.Initiatives = doc.Initiatives
	}
	if err := out.Check(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return out, nil
}

// Change reads the initiatives, lets change edit them and writes them back,
// while no other roady process does.
func (s *InitiativeStore) Change(change func(*planning.Initiatives) error) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("make the place for initiatives: %w", err)
	}
	path := filepath.Join(s.dir, initiativesFile)
	return withFileLock(path, func() error {
		all, err := s.Load()
		if err != nil {
			return err
		}
		if err := change(all); err != nil {
			return err
		}
		if err := all.Check(); err != nil {
			return err
		}
		data, err := json.MarshalIndent(initiativesDocument{Format: initiativesFormat, Initiatives: all.Initiatives}, "", "  ")
		if err != nil {
			return err
		}
		if len(data) >= initiativesLimit {
			return fmt.Errorf("%s would be too large to read again: nothing was written", path)
		}
		// For whoever keeps their home directory in git.
		if err := replaceFile(filepath.Join(s.dir, ".gitignore"), []byte("*\n"), 0o600); err != nil {
			return err
		}
		return replaceFile(path, append(data, '\n'), 0o600)
	})
}
