package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"gopkg.in/yaml.v3"
)

type adoptionFile struct {
	data   []byte
	mode   fs.FileMode
	exists bool
}

func readAdoptionFile(path string) (adoptionFile, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return adoptionFile{}, nil
	}
	if err != nil {
		return adoptionFile{}, err
	}
	data, err := readOwn(path)
	return adoptionFile{data: data, mode: info.Mode().Perm(), exists: true}, err
}

// Save encodes and checks every output before publishing any of them. A dry
// run performs the same checks without creating locks, backups or directories.
func (a *Adoption) Save(ctx context.Context, result AdoptionPlan, dryRun bool) error {
	writes, err := a.outputFiles(result)
	if err != nil {
		return err
	}
	if err := a.checkUnchanged(ctx); err != nil || dryRun {
		return err
	}
	common, _, ok := gitCommonDir(a.repo.root)
	if !ok {
		return fmt.Errorf("git directory disappeared before the adoption")
	}
	return withFileLock(filepath.Join(common, "roady-adopt"), func() error {
		return a.publishLocked(ctx, writes)
	})
}

func (a *Adoption) publishLocked(ctx context.Context, writes map[string][]byte) (err error) {
	if err := a.checkDirectories(); err != nil {
		return err
	}
	state, shared := a.repo.StateLocation()
	dirs := &adoptionTransaction{}
	defer func() { err = dirs.close(err) }()
	if shared {
		if err := checkSharedAdoptionDirectory(state); err != nil {
			return err
		}
	}
	if err := dirs.makeParents(filepath.Dir(state)); err != nil {
		return err
	}
	var locks, checkoutLocks []string
	for _, name := range []string{IntentLockFile, SpecFile, SpecLockFile, PlanFile, ProjectsFile, EventsFile} {
		locks = append(locks, filepath.Join(a.repo.ProjectBase(), name))
	}
	locks = append(locks, state)
	for _, name := range a.names {
		if path := a.sourceState[name]; path != "" {
			if err := checkSharedAdoptionDirectory(path); err != nil {
				return err
			}
			locks = append(locks, path)
		}
	}
	for _, path := range locks {
		if rel := relativePath(a.repo.ProjectBase(), path); filepath.IsLocal(rel) {
			checkoutLocks = append(checkoutLocks, RoadyDir+"/"+filepath.ToSlash(rel)+".lock")
		}
	}
	return withAdoptionLocks(locks, func() error {
		if err := a.checkUnchanged(ctx, checkoutLocks...); err != nil {
			return err
		}
		return a.publish(writes)
	})
}

func withAdoptionLocks(paths []string, fn func() error) error {
	if len(paths) == 0 {
		return fn()
	}
	return withFileLock(paths[0], func() error { return withAdoptionLocks(paths[1:], fn) })
}

func (a *Adoption) checkUnchanged(ctx context.Context, locks ...string) error {
	if err := a.checkGit(ctx, locks...); err != nil {
		return err
	}
	if err := a.checkDirectories(); err != nil {
		return err
	}
	for _, name := range a.names {
		if _, err := a.checkSeparateArtifacts(ctx, name); err != nil {
			return fmt.Errorf("separate plan %q: %w", name, err)
		}
	}
	for path, before := range a.snapshot {
		if !filepath.IsLocal(relativePath(a.repo.ProjectBase(), path)) {
			if err := checkSharedAdoptionDirectory(path); err != nil {
				return err
			}
		}
		if err := checkAdoptionFile(path, path, before); err != nil {
			return err
		}
	}
	return nil
}

func checkAdoptionFile(path, actual string, before adoptionFile) error {
	now, err := readAdoptionFile(actual)
	if err != nil {
		return errors.Join(adoptionWriteConflict(path), err)
	}
	if now.exists != before.exists || now.mode != before.mode || !bytes.Equal(now.data, before.data) {
		return adoptionWriteConflict(path)
	}
	return nil
}

func adoptionWriteConflict(path string) error {
	return fmt.Errorf("%s was changed during adoption. Review the change and try again", path)
}

func relativePath(base, path string) string {
	rel, _ := filepath.Rel(base, path)
	return rel
}

func (a *Adoption) outputFiles(result AdoptionPlan) (map[string][]byte, error) {
	bare, extras := detachTaskExtras(result.Plan, nil)
	var files = map[string][]byte{}
	for name, value := range map[string]any{PlanFile: bare, SpecLockFile: result.Lock, StateFile: result.State} {
		data, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("encode %s: %w", name, err)
		}
		files[name] = data
	}
	if extras != nil {
		data, err := extras.encode()
		if err != nil {
			return nil, fmt.Errorf("encode %s: %w", TasksFile, err)
		}
		files[TasksFile] = data
	}
	var err error
	if files[SpecFile], err = yaml.Marshal(result.Spec); err != nil {
		return nil, err
	}
	if files[ProjectsFile], err = encodeProjects(result.Catalog); err != nil {
		return nil, err
	}
	files[EventsFile] = result.Log
	writes := make(map[string][]byte, len(files)+1)
	for name, data := range files {
		if err := planning.RefusePrivate(name, data); err != nil {
			return nil, err
		}
		writes[filepath.Join(a.repo.ProjectBase(), name)] = data
	}
	if path, shared := a.repo.StateLocation(); shared {
		if _, ok := a.snapshot[path]; !ok {
			return nil, fmt.Errorf("execution state location changed during adoption")
		}
		writes[path] = files[StateFile]
	}
	return writes, nil
}

type adoptionTransaction struct {
	checks  []func() error
	undo    []func() error
	cleanup []func() error
}

func (tx *adoptionTransaction) close(err error) error {
	if err == nil {
		for _, check := range tx.checks {
			if err = check(); err != nil {
				break
			}
		}
	}
	if err != nil {
		var restoreErr error
		for i := len(tx.undo) - 1; i >= 0; i-- {
			restoreErr = errors.Join(restoreErr, tx.undo[i]())
		}
		if restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore adoption backups: %w", restoreErr))
		}
	}
	for i := len(tx.cleanup) - 1; i >= 0; i-- {
		if cleanupErr := tx.cleanup[i](); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("remove adoption backup: %w", cleanupErr))
		}
	}
	return err
}

func (a *Adoption) publish(writes map[string][]byte) (err error) {
	tx := &adoptionTransaction{}
	defer func() { err = tx.close(err) }()
	remaining := maps.Clone(a.snapshot)
	paths := slices.Sorted(maps.Keys(writes))
	for _, path := range paths {
		if err := tx.replace(path, writes[path], a.snapshot[path]); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
		delete(remaining, path)
	}
	for _, name := range a.names {
		if path := a.sourceState[name]; path != "" {
			if err := tx.moveAside(path, func(backup string) error {
				return checkAdoptionFile(path, backup, a.snapshot[path])
			}); err != nil {
				return fmt.Errorf("move shared state for %q: %w", name, err)
			}
			delete(remaining, path)
		}
	}
	for _, name := range a.names {
		path := filepath.Join(a.repo.ProjectBase(), ProjectsDir, name)
		files := map[string]adoptionFile{}
		for file, before := range remaining {
			if filepath.Dir(file) == path {
				files[filepath.Base(file)] = before
				delete(remaining, file)
			}
		}
		if err := tx.moveAside(path, func(backup string) error {
			return checkAdoptionFolder(path, backup, files)
		}); err != nil {
			return fmt.Errorf("remove separate plan %q: %w", name, err)
		}
	}
	for path, before := range remaining {
		tx.checks = append(tx.checks, func() error { return checkAdoptionFile(path, path, before) })
	}
	return nil
}

func checkAdoptionFolder(path, backup string, files map[string]adoptionFile) error {
	if err := adoptionDirectory(backup); err != nil {
		return errors.Join(adoptionWriteConflict(path), err)
	}
	entries, err := os.ReadDir(backup)
	if err != nil {
		return errors.Join(adoptionWriteConflict(path), err)
	}
	for _, entry := range entries {
		if !files[entry.Name()].exists {
			return adoptionWriteConflict(filepath.Join(path, entry.Name()))
		}
	}
	for name, before := range files {
		if err := checkAdoptionFile(filepath.Join(path, name), filepath.Join(backup, name), before); err != nil {
			return err
		}
	}
	return nil
}

func (tx *adoptionTransaction) replace(path string, data []byte, before adoptionFile) error {
	if before.exists && bytes.Equal(data, before.data) {
		tx.checks = append(tx.checks, func() error { return checkAdoptionFile(path, path, before) })
		return nil
	}
	if err := tx.makeParents(filepath.Dir(path)); err != nil {
		return err
	}
	dir, err := tx.backupDir(path)
	if err != nil {
		return err
	}
	output := adoptionFile{data: data, mode: 0o600, exists: true}
	if before.exists {
		output.mode = before.mode
	}
	staged := filepath.Join(dir, "staged")
	if err := replaceFile(staged, output.data, output.mode); err != nil {
		return err
	}
	backup := filepath.Join(dir, "original")
	if before.exists {
		// Move the inode currently at the path, including any late replacement.
		if err := os.Rename(path, backup); err != nil {
			return errors.Join(adoptionWriteConflict(path), err)
		}
		tx.checks = append(tx.checks, func() error { return checkAdoptionFile(path, backup, before) })
	}
	installed := false
	tx.undo = append(tx.undo, func() error { return restoreAdoptionPath(path, dir, before.exists, installed, output) })
	// Install without overwriting a file a writer created after the move.
	if err := os.Link(staged, path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return adoptionWriteConflict(path)
		}
		return err
	}
	installed = true
	tx.checks = append(tx.checks, func() error { return checkAdoptionFile(path, path, output) })
	return nil
}

func (tx *adoptionTransaction) moveAside(path string, check func(string) error) error {
	dir, err := tx.backupDir(path)
	if err != nil {
		return err
	}
	backup := filepath.Join(dir, "original")
	if err := os.Rename(path, backup); err != nil {
		return err
	}
	tx.undo = append(tx.undo, func() error { return restoreAdoptionPath(path, dir, true, false, adoptionFile{}) })
	tx.checks = append(tx.checks, func() error {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			return errors.Join(adoptionWriteConflict(path), err)
		}
		return check(backup)
	})
	return nil
}

func restoreAdoptionPath(path, dir string, hadOriginal, installed bool, output adoptionFile) error {
	if !hadOriginal && !installed {
		return nil
	}
	backup, late := filepath.Join(dir, "original"), filepath.Join(dir, "late")
	// Set aside a recreated path before restoring, so a rollback cannot
	// overwrite work made on the published file or on a retired path.
	err := os.Rename(path, late)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var recovery error
	if err == nil {
		recovery = recoverAdoptionWrite(path, backup, late, hadOriginal, installed, output)
	}
	if hadOriginal {
		return errors.Join(recovery, restoreAdoptionOriginal(backup, path))
	}
	return recovery
}

func recoverAdoptionWrite(path, backup, late string, hadOriginal, installed bool, output adoptionFile) error {
	isLog := filepath.Base(path) == EventsFile
	if installed || isLog {
		current, err := readAdoptionFile(late)
		if err == nil && installed && current.mode == output.mode && bytes.Equal(current.data, output.data) {
			return nil
		}
		if err == nil && isLog && (!installed || bytes.HasPrefix(current.data, output.data)) {
			suffix := current.data
			if installed {
				suffix = suffix[len(output.data):]
			}
			if !hadOriginal {
				if err := replaceFile(backup, suffix, current.mode); err != nil {
					return err
				}
				return os.Link(backup, path)
			}
			f, err := openOwn(backup, os.O_APPEND|os.O_WRONLY)
			if err != nil {
				return err
			}
			_, err = f.Write(suffix)
			return errors.Join(err, f.Close())
		}
	}
	return fmt.Errorf("a concurrent write to %s was kept at %s", path, late)
}

func restoreAdoptionOriginal(backup, path string) error {
	info, err := os.Lstat(backup)
	if err != nil {
		return err
	}
	if info.Mode().IsRegular() {
		// Keep any file a writer created while the published file was moved aside.
		return os.Link(backup, path)
	}
	return os.Rename(backup, path)
}

func (tx *adoptionTransaction) backupDir(path string) (string, error) {
	dir, err := os.MkdirTemp(filepath.Dir(path), ".roady-adopt-*")
	if err == nil {
		tx.cleanup = append(tx.cleanup, func() error { return os.RemoveAll(dir) })
	}
	return dir, err
}

func (tx *adoptionTransaction) makeParents(path string) error {
	info, err := os.Lstat(path)
	if err == nil {
		if info.IsDir() {
			return nil
		}
		return fmt.Errorf("%s is not an ordinary directory", path)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := tx.makeParents(filepath.Dir(path)); err != nil {
		return err
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		return err
	}
	tx.undo = append(tx.undo, func() error {
		err := os.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
	return nil
}
