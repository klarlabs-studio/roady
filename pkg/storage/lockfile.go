package storage

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// Two agents run two roady processes over the same .roady/. A version check
// alone leaves a window between reading the version on disk and writing the
// file, in which both can pass and both write: two claims on one task. The
// check and the write therefore happen while holding a lock.
//
// The lock is an operating-system advisory lock (flock on Unix, LockFileEx on
// Windows) on path+".lock". The kernel releases it when its holder exits,
// however it exits, so there is no stale lock to guess at and break: a holder
// keeps the lock for as long as it works, and a dead one never blocks anyone.
// An earlier version used an O_EXCL file and broke it when it was older than
// 30 s. That let a slow holder lose its lock, and let two waiters both break
// the same stale lock and both enter (docs/adr/0001-file-locking.md).

const lockPoll = 5 * time.Millisecond

// lockWait bounds how long a writer waits for another to finish.
var lockWait = 10 * time.Second

// withFileLock runs fn while holding the lock on path+".lock".
func withFileLock(path string, fn func() error) error {
	lock := path + ".lock"
	deadline := time.Now().Add(lockWait)
	for {
		f, held, err := acquire(lock)
		if err != nil {
			return fmt.Errorf("lock %s: %w", filepath.Base(path), err)
		}
		if held {
			defer release(f, lock)
			return fn()
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s is locked by another roady process; it is still working, try again", filepath.Base(path))
		}
		time.Sleep(lockPoll)
	}
}

// acquire tries once to lock the file at lock. It reports held=false, with no
// error, when another process holds it.
func acquire(lock string) (*os.File, bool, error) {
	f, err := openOwn(lock, os.O_CREATE|os.O_RDWR)
	if err != nil {
		return nil, false, err
	}
	ok, err := tryLockFile(f)
	if err != nil || !ok {
		_ = f.Close()
		return nil, false, err
	}
	// A holder removes the file as it releases it. If that happened between
	// our open and our lock, we hold a lock on a file nobody else will open:
	// let go and try the path again.
	if !samePath(f, lock) {
		_ = unlockFile(f)
		_ = f.Close()
		return nil, false, nil
	}
	return f, true, nil
}

// openOwn opens a file of roady's. Anything else in its place, such as a link,
// is refused.
func openOwn(path string, flag int) (*os.File, error) {
	if err := ordinary(path); err != nil {
		return nil, err
	}
	return os.OpenFile(path, flag, 0o600) // #nosec G304 -- path is resolved by the repository
}

// ordinary refuses anything but a file, or nothing yet.
func ordinary(path string) error {
	info, err := os.Lstat(path)
	switch {
	case os.IsNotExist(err):
		return nil
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is not an ordinary file", path)
	}
	return nil
}

// projectFiles are checked when opening the plan store. The optional project
// catalog is checked when an operation uses it.
var projectFiles = []string{SpecFile, SpecLockFile, PlanFile, TasksFile, StateFile, PolicyFile, EventsFile}

// CheckFiles refuses a project with anything but ordinary files. Whoever opens
// a project asks this once, so that no command has to.
func (r *FilesystemRepository) CheckFiles() error {
	for _, name := range projectFiles {
		path, err := r.ResolvePath(name)
		if err != nil {
			return err
		}
		if err := ordinary(path); err != nil {
			return err
		}
	}
	state, _ := r.StateLocation() // the one the worktrees share
	return ordinary(state)
}

// readOwn reads a file of roady's.
func readOwn(path string) ([]byte, error) {
	f, err := openOwn(path, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

// release removes the lock file, then lets go of the lock. Removing first
// means a waiter that opened this file finds it gone once it gets the lock,
// and retries on the path instead of entering beside the next holder.
func release(f *os.File, lock string) {
	_ = os.Remove(lock) // fails harmlessly on Windows while others have it open
	_ = unlockFile(f)
	_ = f.Close()
}

func samePath(f *os.File, path string) bool {
	held, err := f.Stat()
	if err != nil {
		return false
	}
	onDisk, err := os.Lstat(path)
	return err == nil && os.SameFile(held, onDisk)
}

// writeFileAtomic is replaceFile for a file of the repository, which must not
// name a private task.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := planning.RefusePrivate(filepath.Base(path), data); err != nil {
		return err
	}
	return replaceFile(path, data, perm)
}

// write replaces a file of this repository.
func (r *FilesystemRepository) write(path string, data []byte) error {
	if err := ordinary(path); err != nil {
		return err
	}
	if r.IsPrivate() {
		return replaceFile(path, data, 0o600)
	}
	return writeFileAtomic(path, data, 0o600)
}

// replaceFile replaces path with data so a reader never sees a half written
// file.
func replaceFile(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(perm)
	}
	if err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
