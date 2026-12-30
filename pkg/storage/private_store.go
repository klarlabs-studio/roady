package storage

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Private tasks are kept out of the repository, in the user's data directory.
// A project's private tasks are a roady project themselves, in a directory
// with a random name (an entry); project.json in it says whose they are:
//
//	<data>/roady/private/<id>/project.json, plan.json, state.json, ...
//
// An entry is found through the remote, which all clones share, and through a
// pointer to it in the clone's own git directory. When the two disagree, the
// remote has changed, and a person decides.

const (
	privateFormat  = 1
	privateFile    = "project.json"
	privatePointer = "private"
)

// errNoPrivatePlace is why a project cannot have private tasks.
type errNoPrivatePlace struct{ reason string }

func (e errNoPrivatePlace) Error() string { return "no place for private tasks: " + e.reason }

// PrivateElsewhereError says the private tasks of this repository are stored
// for another remote than the one it has now.
type PrivateElsewhereError struct {
	Stored, Now string // the remotes, "" for none
	Taken       bool   // there are private tasks for the remote it has now as well
}

func (e *PrivateElsewhereError) Error() string {
	name := func(remote string) string {
		if remote == "" {
			return "no remote"
		}
		return remote
	}
	msg := fmt.Sprintf("the private tasks of this repository are stored for %s, and it now has %s", name(e.Stored), name(e.Now))
	if e.Taken {
		msg += ", which has private tasks of its own"
	}
	return msg
}

type privateEntry struct {
	Format int `json:"format"`
	// Name is the folder of the repository, for people who look at the store.
	Name string `json:"name"`
	// Remote is the repository's address as git has it, never with a secret.
	Remote string `json:"remote,omitempty"`
	// Base is where the project is in the repository.
	Base string `json:"base"`

	id  string
	dir string
	err error // why it cannot be read
}

// privatePlace is where the private tasks of one project belong.
type privatePlace struct {
	repo        *FilesystemRepository
	dir         string // of all entries
	common, top string
	base        string
	pointerFile string // in common
}

func privateDataDir() (string, error) {
	if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "roady", "private"), nil
	}
	if runtime.GOOS == "windows" {
		if dir := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(dir) {
			return filepath.Join(dir, "roady", "private"), nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "", errNoPrivatePlace{"there is no home directory; XDG_DATA_HOME can name one"}
	}
	return filepath.Join(home, ".local", "share", "roady", "private"), nil
}

func placeOf(r *FilesystemRepository) (privatePlace, error) {
	common, top, ok := gitCommonDir(r.root)
	if !ok {
		return privatePlace{}, errNoPrivatePlace{"this project is not in a git repository"}
	}
	dir, err := privateDataDir()
	if err != nil {
		return privatePlace{}, err
	}
	abs, err := filepath.Abs(r.ProjectBase())
	if err != nil {
		return privatePlace{}, err
	}
	base, err := filepath.Rel(top, abs)
	if err != nil || base == ".." || strings.HasPrefix(base, ".."+string(filepath.Separator)) {
		return privatePlace{}, errNoPrivatePlace{"this project is not in a git repository"}
	}
	if !utf8.ValidString(base) { // project.json could not name it
		return privatePlace{}, errNoPrivatePlace{"the name of this project's folder is not valid UTF-8"}
	}
	return privatePlace{repo: r, dir: dir, common: common, top: top, base: filepath.ToSlash(base),
		pointerFile: filepath.Join(SharedStateDir, base, privatePointer)}, nil
}

// OpenPrivate returns the repository of a project's private tasks, or nil when
// it has none or cannot have any.
func OpenPrivate(r *FilesystemRepository) (*FilesystemRepository, error) {
	return openPrivate(r, false)
}

// OpenPrivateReadOnly locates private tasks without locking the store or
// recording a pointer in this clone.
func OpenPrivateReadOnly(r *FilesystemRepository) (*FilesystemRepository, error) {
	return openPrivate(r, true)
}

func openPrivate(r *FilesystemRepository, readOnly bool) (*FilesystemRepository, error) {
	place, err := placeOf(r)
	var none errNoPrivatePlace
	if errors.As(err, &none) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	id, pointerErr := place.pointer() // before the store: another process may be making both
	if info, err := os.Stat(place.dir); err != nil || !info.IsDir() {
		switch {
		case pointerErr != nil || id == "": // this project never had any
			return nil, pointerErr
		case err == nil || errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR):
			return nil, place.gone(id)
		}
		return nil, fmt.Errorf("read the private tasks: %w", err)
	}
	var private *FilesystemRepository
	open := func() error {
		found, err := place.find()
		if err != nil {
			return err
		}
		if found.use == nil {
			if found.pointed != nil {
				return found.remoteErr
			}
			return nil
		}
		if readOnly {
			private, err = place.repository(found.use)
		} else {
			private, err = place.open(found.use)
		}
		return err
	}
	if readOnly {
		err = open()
	} else {
		err = place.locked(open)
	}
	return private, err
}

// CreatePrivate returns the repository of a project's private tasks, making an
// empty one when there is none.
func CreatePrivate(r *FilesystemRepository) (*FilesystemRepository, error) {
	place, err := placeOf(r)
	if err != nil {
		return nil, err
	}
	var private *FilesystemRepository
	err = place.locked(func() error {
		found, err := place.find()
		if err != nil {
			return err
		}
		if found.remoteErr != nil {
			return found.remoteErr
		}
		if found.use == nil {
			if found.unread != nil {
				return found.unread // it may be this project's
			}
			if found.use, err = place.create(found.remote); err != nil {
				return err
			}
		}
		private, err = place.open(found.use)
		return err
	})
	return private, err
}

// MovePrivate takes the private tasks along to the remote the repository has
// now.
func MovePrivate(r *FilesystemRepository) error {
	return changeStored(r, func(place privatePlace, stored, now *privateEntry, remote string, unread error) error {
		if now != nil {
			return &PrivateElsewhereError{Stored: stored.Remote, Now: remote, Taken: true}
		}
		if unread != nil {
			return unread // it may belong to the new remote
		}
		stored.Remote = remote
		return stored.save()
	})
}

// LeavePrivate leaves the private tasks with the remote they are stored for,
// and returns the directory they stay in. This clone starts without them, or
// with those of the remote it has now.
func LeavePrivate(r *FilesystemRepository) (stays string, err error) {
	err = changeStored(r, func(place privatePlace, stored, now *privateEntry, _ string, _ error) error {
		stays = stored.dir
		if now != nil {
			return place.point(now)
		}
		return place.unpoint()
	})
	return stays, err
}

// changeStored settles where the private tasks belong after the remote changed.
func changeStored(r *FilesystemRepository, change func(place privatePlace, stored, now *privateEntry, remote string, unread error) error) error {
	place, err := placeOf(r)
	if err != nil {
		return err
	}
	return place.locked(func() error {
		found, err := place.find()
		var elsewhere *PrivateElsewhereError
		switch {
		case errors.As(err, &elsewhere):
			return change(place, found.pointed, found.byRemote, found.remote, found.unread)
		case err != nil:
			return err
		case found.remoteErr != nil:
			return found.remoteErr
		}
		return errors.New("the remote of this repository has not changed; there is nothing to decide")
	})
}

// locked runs fn while no other process adds an entry or changes whose it is.
func (p privatePlace) locked(fn func() error) error {
	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return errNoPrivatePlace{err.Error()}
	}
	return withFileLock(filepath.Join(p.dir, "index"), fn)
}

type privateFound struct {
	use               *privateEntry // the one that counts
	pointed, byRemote *privateEntry
	remote            string
	remoteErr         error
	unread            error // an entry that cannot be read
}

// find looks for the project's entry. It returns what it found next to a
// PrivateElsewhereError as well.
func (p privatePlace) find() (privateFound, error) {
	var f privateFound
	dirs, err := os.ReadDir(p.dir)
	if err != nil {
		return f, fmt.Errorf("read the private tasks: %w", err)
	}
	pointer, err := p.pointer()
	if err != nil {
		return f, err
	}
	f.remote, f.remoteErr = projectRemote(p.common)
	mine := func(e *privateEntry) bool { return f.remote != "" && e.Remote == f.remote && e.Base == p.base }
	var entries []*privateEntry
	there := pointer == ""
	for _, d := range dirs {
		if !d.IsDir() || !privateEntryID.MatchString(d.Name()) {
			continue
		}
		e := readPrivateEntry(filepath.Join(p.dir, d.Name()))
		if e == nil {
			continue
		}
		if e.err != nil {
			f.unread = e.err
			if e.id == pointer || mine(e) {
				return f, e.err
			}
			continue
		}
		there = there || e.id == pointer
		if e.id == pointer && e.Base == p.base {
			f.pointed = e
		}
		entries = append(entries, e)
	}
	if !there {
		return f, p.gone(pointer)
	}
	if f.remoteErr != nil {
		return f, nil
	}
	for _, e := range entries {
		if mine(e) {
			f.byRemote = e
		}
	}
	switch {
	case f.pointed == nil:
		f.use = f.byRemote
	case f.pointed == f.byRemote || (f.remote == "" && f.pointed.Remote == ""):
		f.use = f.pointed
	default:
		return f, &PrivateElsewhereError{Stored: f.pointed.Remote, Now: f.remote, Taken: f.byRemote != nil}
	}
	return f, nil
}

var privateEntryID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// pointer is the entry this clone used last, or "".
func (p privatePlace) pointer() (string, error) {
	var raw []byte
	err := p.inGitDir(func(root *os.Root) (err error) {
		raw, err = readSmallFile(root, p.pointerFile, 64)
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("where are the private tasks: %w", err)
	}
	id := strings.TrimSpace(string(raw))
	if !privateEntryID.MatchString(id) {
		return "", fmt.Errorf("%s does not say where the private tasks are", filepath.Join(p.common, p.pointerFile))
	}
	return id, nil
}

// gone is the error for a pointer that leads to no entry.
func (p privatePlace) gone(id string) error {
	return fmt.Errorf("the private tasks of this repository are not in %s any more; without them, delete %s", filepath.Join(p.dir, id), filepath.Join(p.common, p.pointerFile))
}

// readSmallFile reads an ordinary file in root. A link or a pipe is none.
func readSmallFile(root *os.Root, name string, limit int64) ([]byte, error) {
	other := fmt.Errorf("%s is not the file roady wrote", filepath.Join(root.Name(), name))
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, other
	}
	// It may be another one by now, so do not wait for a pipe, and look again.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if info, err = f.Stat(); err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, other
	}
	return io.ReadAll(io.LimitReader(f, limit))
}

// inGitDir runs fn on the git directory. No link leads it out of there.
func (p privatePlace) inGitDir(fn func(root *os.Root) error) error {
	root, err := os.OpenRoot(p.common)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return fn(root)
}

func (p privatePlace) point(e *privateEntry) error {
	return p.inGitDir(func(root *os.Root) error {
		if err := root.MkdirAll(filepath.Dir(p.pointerFile), 0o700); err != nil {
			return err
		}
		tmp := p.pointerFile + "." + rand.Text()
		f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = f.WriteString(e.id + "\n")
		if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
			err = root.Rename(tmp, p.pointerFile)
		}
		if err != nil {
			return errors.Join(err, root.Remove(tmp))
		}
		return nil
	})
}

func (p privatePlace) unpoint() error {
	return p.inGitDir(func(root *os.Root) error { return root.Remove(p.pointerFile) })
}

func (p privatePlace) create(remote string) (*privateEntry, error) {
	// For whoever keeps their home directory in git. It is roady's file: with
	// other rules in it, git could take the store.
	if err := replaceFile(filepath.Join(p.dir, ".gitignore"), []byte("*\n"), 0o600); err != nil {
		return nil, errNoPrivatePlace{err.Error()}
	}
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	id := hex.EncodeToString(random[:])
	e := &privateEntry{Format: privateFormat, Name: filepath.Base(p.top), Remote: remote, Base: p.base, id: id, dir: filepath.Join(p.dir, id)}
	if err := os.Mkdir(e.dir, 0o700); err != nil {
		return nil, errNoPrivatePlace{err.Error()}
	}
	// project.json comes last: only with it other clones see the entry, and
	// until then there is nothing of theirs in it.
	err := p.point(e)
	if err == nil {
		err = e.save()
	}
	if err != nil {
		_ = p.unpoint() // it may not be there
		return nil, errors.Join(err, os.Remove(e.dir))
	}
	return e, nil
}

func (p privatePlace) open(e *privateEntry) (*FilesystemRepository, error) {
	private, err := p.repository(e)
	if err != nil {
		return nil, err
	}
	if id, err := p.pointer(); err != nil || id != e.id {
		// Without it a change of the remote would go unnoticed here.
		if err := p.point(e); err != nil {
			return nil, fmt.Errorf("remember where the private tasks are: %w", err)
		}
	}
	return private, nil
}

func (p privatePlace) repository(e *privateEntry) (*FilesystemRepository, error) {
	if err := e.readableByOthers(); err != nil {
		return nil, err
	}
	private := *p.repo
	private.publicRepo, private.privateDir = p.repo, e.dir
	return &private, nil
}

// readPrivateEntry returns nil for a directory whose creation was cut off.
func readPrivateEntry(dir string) *privateEntry {
	e := &privateEntry{id: filepath.Base(dir), dir: dir}
	path := filepath.Join(dir, privateFile)
	var raw []byte
	root, err := os.OpenRoot(dir)
	if err == nil {
		raw, err = readSmallFile(root, privateFile, 64<<10)
		_ = root.Close()
	}
	if errors.Is(err, fs.ErrNotExist) && emptyDir(dir) {
		return nil
	}
	if err != nil {
		e.err = fmt.Errorf("read the private tasks: %w", err)
		return e
	}
	var head struct { // what every format keeps
		Format int    `json:"format"`
		Remote string `json:"remote"`
		Base   string `json:"base"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		e.err = fmt.Errorf("read %s: %w", path, err)
		return e
	}
	e.Remote, e.Base = head.Remote, head.Base
	if head.Format != privateFormat {
		e.err = fmt.Errorf("%s has format %d, and this roady reads %d: use a newer one", path, head.Format, privateFormat)
		return e
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(e); err != nil {
		e.err = fmt.Errorf("read %s: %w", path, err)
	} else if e.Base == "" {
		e.err = fmt.Errorf("%s does not say which project it belongs to", path)
	}
	return e
}

// emptyDir reports whether nothing but files being written is in dir.
func emptyDir(dir string) bool {
	files, err := os.ReadDir(dir)
	for _, f := range files {
		if !strings.HasPrefix(f.Name(), ".") {
			return false
		}
	}
	return err == nil
}

func (e *privateEntry) save() error {
	raw, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(filepath.Join(e.dir, privateFile), append(raw, '\n'), 0o600)
}

// readableByOthers refuses an entry other users of the machine can read, and
// one with a link or a pipe in it.
func (e *privateEntry) readableByOthers() error {
	return filepath.WalkDir(e.dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // a file another process just replaced
		}
		if err != nil {
			return err
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a file roady wrote", path)
		}
		// On Windows access follows from the user's profile.
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
			return fmt.Errorf("others can read the private tasks: `chmod -R go-rwx '%s'`", e.dir)
		}
		return nil
	})
}

// IsPrivate reports whether this is the repository of a project's private
// tasks. Its files are outside the repository; Root is still the project's.
func (r *FilesystemRepository) IsPrivate() bool { return r.privateDir != "" }

// EventStore returns the log of this repository.
func (r *FilesystemRepository) EventStore() (*FileEventStore, error) {
	store, err := NewFileEventStore(r.ProjectBase())
	if err != nil {
		return nil, err
	}
	store.private = r.IsPrivate()
	return store, nil
}
