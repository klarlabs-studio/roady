package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// MergeSides are the versions of something git could not merge. Base is the
// zero value when the sides have no common version.
type MergeSides[T any] struct{ Base, Ours, Theirs T }

// Unmerged is what a stopped git merge left in this project's directory.
type Unmerged struct {
	// Plan holds plan.json with tasks.json. State and Projects hold their own
	// files. A field can be nil when git merged the files without showing the sides.
	Plan     *MergeSides[*planning.Plan]
	State    *MergeSides[*planning.ExecutionState]
	Projects *MergeSides[*planning.ProjectCatalog]
	// Log is the audit log, with the events of both sides when git stopped on it.
	Log []byte
	// Files are the ones git stopped on, Others those of them that need a
	// person, both by name.
	Files  []string
	Others []string
}

// ReadUnmerged reads both sides of a stopped merge from git, also of the files
// git merged by itself: a task is in several files.
func (r *FilesystemRepository) ReadUnmerged() (*Unmerged, error) {
	stages, err := r.stagesOf("--unmerged")
	if err != nil {
		return nil, err
	}
	u := &Unmerged{}
	for name, blobs := range stages {
		switch name {
		case PlanFile, TasksFile, ProjectsFile, StateFile, EventsFile:
			u.Files = append(u.Files, name)
			if err := r.checkOpen(name, blobs); err != nil {
				return nil, err
			}
		default:
			u.Others = append(u.Others, name)
		}
	}
	if len(u.Files) == 0 {
		return u, nil
	}
	resolved, err := r.stagesOf("--resolve-undo")
	if err != nil {
		return nil, err
	}
	src := mergeSource{r: r, stages: stages, resolved: resolved}
	if src.commits, src.known, err = r.mergedCommits(); err != nil {
		return nil, err
	}
	if u.Plan, err = src.plan(); err != nil {
		return nil, err
	}
	if u.State, err = src.state(); err != nil {
		return nil, err
	}
	if u.Projects, err = src.projects(); err != nil {
		return nil, err
	}
	u.Log, err = src.log()
	return u, err
}

// checkOpen refuses a conflict that is not for roady to settle: a file one side
// deleted, and one somebody is settling by hand.
func (r *FilesystemRepository) checkOpen(name string, blobs [3]string) error {
	if blobs[1] == "" || blobs[2] == "" {
		return fmt.Errorf("%s was deleted on one side and changed on the other: keep or remove it yourself, then `git add` or `git rm` it", name)
	}
	if name == EventsFile || r.isMirror(name) {
		return nil // roady itself writes these while the merge is stopped
	}
	s, err := r.readBlobs(name, blobs)
	if err != nil {
		return err
	}
	now, err := r.readProjectFile(name)
	if err != nil {
		return err
	}
	// Git leaves one version when it may not merge the text (`binary`).
	if bytes.Equal(now, s.Ours) || bytes.Equal(now, s.Theirs) {
		return nil
	}
	own, err := r.leftByGit(now, s)
	if err != nil || own {
		return err
	}
	return fmt.Errorf("%s has changes of yours beside the conflict: settle it and `git add` it, or drop them with `git checkout --merge -- %s`", name, name)
}

// isMirror reports whether a file only repeats the state the worktrees share.
func (r *FilesystemRepository) isMirror(name string) bool {
	_, shared := r.StateLocation()
	return shared && name == StateFile
}

// mergeSource knows where the versions of a file are.
type mergeSource struct {
	r        *FilesystemRepository
	stages   map[string][3]string // open conflicts
	resolved map[string][3]string // conflicts settled with `git add`
	commits  [3]string
	known    bool // the commits
}

// sides are the versions of one file. A file somebody settled counts the same
// on every side. known is false when git does not say.
func (m mergeSource) sides(name string) (s MergeSides[[]byte], known bool, err error) {
	if blobs, open := m.stages[name]; open {
		s, err = m.r.readBlobs(name, blobs)
		return s, true, err
	}
	settled, byHand := m.resolved[name]
	mirror := m.r.isMirror(name)
	if mirror && byHand && settled[1] != "" && settled[2] != "" {
		s, err = m.r.readBlobs(name, settled) // the shared state was not settled with it
		return s, true, err
	}
	if !mirror {
		// Roady may write this file too, and must not take unsaved work with it.
		changed, err := m.r.Unstaged(name)
		if err != nil {
			return s, false, err
		}
		if changed {
			return s, false, fmt.Errorf("%s has changes that are neither committed nor staged: `git add` it first", name)
		}
	}
	now, err := m.r.readProjectFile(name)
	if err != nil && !os.IsNotExist(err) {
		return s, false, err
	}
	if m.known && !byHand {
		var blobs [3]string
		for i, c := range m.commits {
			if blobs[i], err = m.r.blobAt(c, name); err != nil {
				return s, false, err
			}
		}
		if s, err = m.r.readBlobs(name, blobs); err != nil || mirror {
			return s, true, err
		}
		if own, err := m.r.leftByGit(now, s); own || err != nil {
			return s, true, err
		}
	}
	return MergeSides[[]byte]{now, now, now}, false, nil
}

// leftByGit reports whether a file is what git makes of the versions, conflicts
// included, and not something somebody changed since.
func (r *FilesystemRepository) leftByGit(now []byte, s MergeSides[[]byte]) (bool, error) {
	dir, err := os.MkdirTemp("", "roady-merge-*")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	var files []string
	for i, data := range [][]byte{s.Ours, s.Base, s.Theirs} {
		path := filepath.Join(dir, strconv.Itoa(i))
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return false, err
		}
		files = append(files, path)
	}
	// `git merge` looks for changes with histogram, `git checkout --merge` with
	// the default. An older git does not know the option and fails.
	for _, option := range []string{"", "--diff-algorithm=histogram"} {
		args := []string{"merge-file", "-p"}
		if option != "" {
			args = append(args, option)
		}
		cmd := exec.Command("git", append(args, files...)...) // #nosec G204 -- fixed options and files of our own
		cmd.Dir = r.root
		merged, err := cmd.Output()
		var exit *exec.ExitError
		conflicts := errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128 // how many there are
		if err != nil && !conflicts {
			if option != "" {
				continue
			}
			return false, fmt.Errorf("git merge-file: %w", err)
		}
		if bytes.Equal(withoutNames(now), withoutNames(merged)) {
			return true, nil
		}
	}
	return false, nil
}

// withoutNames cuts what git writes behind its conflict markers, the names of
// the versions, and the line ends a checkout on Windows has.
func withoutNames(data []byte) []byte {
	var out bytes.Buffer
	for line := range bytes.Lines(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))) {
		for _, m := range []string{"<<<<<<<", "|||||||", ">>>>>>>"} {
			if bytes.HasPrefix(line, []byte(m)) {
				line = []byte(m + "\n")
			}
		}
		out.Write(line)
	}
	return out.Bytes()
}

// plan reads plan.json and tasks.json together, because a task is in both.
func (m mergeSource) plan() (*MergeSides[*planning.Plan], error) {
	plans, plansKnown, err := m.sides(PlanFile)
	if err != nil {
		return nil, err
	}
	extras, extrasKnown, err := m.sides(TasksFile)
	if err != nil {
		return nil, err
	}
	_, open := m.stages[TasksFile]
	if plans.Base == nil && plans.Ours == nil && plans.Theirs == nil && !open {
		return nil, nil // no plan yet
	}
	if plans.Ours == nil || plans.Theirs == nil {
		return nil, fmt.Errorf("%s is missing on one side or both: put it back, or settle the other files by hand", PlanFile)
	}
	if !plansKnown && !extrasKnown {
		return nil, nil
	}
	out := &MergeSides[*planning.Plan]{}
	if plans.Base != nil {
		if out.Base, err = decodePlan(plans.Base, extras.Base); err != nil {
			return nil, fmt.Errorf("the common version: %w", err)
		}
	}
	if out.Ours, err = decodePlan(plans.Ours, extras.Ours); err != nil {
		return nil, fmt.Errorf("our version: %w", err)
	}
	if out.Theirs, err = decodePlan(plans.Theirs, extras.Theirs); err != nil {
		return nil, fmt.Errorf("their version: %w", err)
	}
	return out, nil
}

// state takes the state every worktree shares for ours: the file in the
// checkout is only its mirror.
func (m mergeSource) state() (*MergeSides[*planning.ExecutionState], error) {
	raw, known, err := m.sides(StateFile)
	if err != nil {
		return nil, err
	}
	if path, shared := m.r.StateLocation(); shared && known {
		data, err := readOwn(path)
		if err == nil {
			raw.Ours = data
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	if !known || raw.Ours == nil || raw.Theirs == nil {
		return nil, nil
	}
	out := &MergeSides[*planning.ExecutionState]{}
	for _, side := range []struct {
		data []byte
		to   **planning.ExecutionState
	}{{raw.Base, &out.Base}, {raw.Ours, &out.Ours}, {raw.Theirs, &out.Theirs}} {
		if side.data == nil {
			continue
		}
		var s planning.ExecutionState
		if err := json.Unmarshal(side.data, &s); err != nil {
			return nil, fmt.Errorf("%s: %w", StateFile, err)
		}
		*side.to = &s
	}
	return out, nil
}

func (m mergeSource) projects() (*MergeSides[*planning.ProjectCatalog], error) {
	if _, open := m.stages[ProjectsFile]; !open {
		if _, err := m.r.readProjectFile(ProjectsFile); err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
	}
	raw, known, err := m.sides(ProjectsFile)
	if err != nil || !known || (raw.Ours == nil && raw.Theirs == nil) {
		return nil, err
	}
	out := &MergeSides[*planning.ProjectCatalog]{}
	if out.Base, err = parseProjects(raw.Base); err != nil {
		return nil, fmt.Errorf("the common version: %w", err)
	}
	if out.Ours, err = parseProjects(raw.Ours); err != nil {
		return nil, fmt.Errorf("our version: %w", err)
	}
	if out.Theirs, err = parseProjects(raw.Theirs); err != nil {
		return nil, fmt.Errorf("their version: %w", err)
	}
	return out, nil
}

func (m mergeSource) log() ([]byte, error) {
	now, err := m.r.readProjectFile(EventsFile)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	blobs, open := m.stages[EventsFile]
	if !open {
		return now, nil
	}
	s, err := m.r.readBlobs(EventsFile, blobs)
	// The file in the checkout has what was recorded since git stopped.
	return unionLines(s.Ours, s.Theirs, withoutMarkers(now)), err
}

// stagesOf maps the project's files in conflict to their blobs: common version,
// ours, theirs. which is --unmerged for those still open, or --resolve-undo
// for those settled with `git add`.
func (r *FilesystemRepository) stagesOf(which string) (map[string][3]string, error) {
	base, err := filepath.Rel(r.root, r.ProjectBase())
	if err != nil {
		return nil, err
	}
	out, err := r.git("ls-files", which, "-z", "--", base)
	if err != nil {
		return nil, fmt.Errorf("read the merge from git: %w", err)
	}
	stages := map[string][3]string{}
	for entry := range strings.SplitSeq(string(out), "\x00") {
		meta, path, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta) // mode, blob, stage
		if !ok || len(fields) != 3 || filepath.Dir(filepath.FromSlash(path)) != base {
			continue // only resolve the files of the repository plan
		}
		name := filepath.Base(path)
		s := stages[name]
		if n := int(fields[2][0] - '1'); n >= 0 && n < len(s) {
			s[n] = fields[1]
		}
		stages[name] = s
	}
	return stages, nil
}

func (r *FilesystemRepository) git(args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...) // #nosec G204 -- fixed subcommands; paths and blob ids come from git itself
	cmd.Dir = r.root
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		line, _, _ := strings.Cut(strings.TrimSpace(string(exit.Stderr)), "\n")
		return nil, fmt.Errorf("git %s: %s (%w)", args[0], line, err)
	}
	return out, err
}

func hasMarkers(data []byte) bool {
	return bytes.HasPrefix(data, []byte("<<<<<<< ")) || bytes.Contains(data, []byte("\n<<<<<<< "))
}

func (r *FilesystemRepository) readProjectFile(name string) ([]byte, error) {
	path, err := r.ResolvePath(name)
	if err != nil {
		return nil, err
	}
	return readOwn(path)
}

func (r *FilesystemRepository) readBlobs(name string, blobs [3]string) (MergeSides[[]byte], error) {
	var s MergeSides[[]byte]
	for i, to := range []*[]byte{&s.Base, &s.Ours, &s.Theirs} {
		if blobs[i] == "" {
			continue
		}
		data, err := r.git("cat-file", "blob", blobs[i])
		if err != nil {
			return s, fmt.Errorf("read %s from git: %w", name, err)
		}
		*to = data
	}
	return s, nil
}

// mergedCommits are the commits of the merge, rebase, cherry-pick or revert
// that stopped: the common one, ours and theirs. ok is false when git does not
// say, as after `git merge --squash`.
func (r *FilesystemRepository) mergedCommits() (commits [3]string, ok bool, err error) {
	commit := func(name string) string {
		out, err := r.git("rev-parse", "--quiet", "--verify", name+"^{commit}")
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	commits[1] = commit("HEAD")
	if other := commit("MERGE_HEAD"); other != "" {
		base, err := r.git("merge-base", commits[1], other)
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			err = nil // the histories share nothing
		}
		return [3]string{strings.TrimSpace(string(base)), commits[1], other}, true, err
	}
	for _, name := range []string{"REBASE_HEAD", "CHERRY_PICK_HEAD"} {
		if other := commit(name); other != "" {
			parent, err := r.parentOf(other)
			return [3]string{parent, commits[1], other}, true, err
		}
	}
	if other := commit("REVERT_HEAD"); other != "" {
		parent, err := r.parentOf(other)
		return [3]string{other, commits[1], parent}, true, err
	}
	return commits, false, nil
}

// parentOf is the first parent of a commit, "" for one that has none.
func (r *FilesystemRepository) parentOf(commit string) (string, error) {
	out, err := r.git("cat-file", "commit", commit)
	for line := range strings.Lines(string(out)) {
		if parent, ok := strings.CutPrefix(line, "parent "); ok {
			return strings.TrimSpace(parent), err
		}
		if strings.TrimSpace(line) == "" {
			break // the message begins
		}
	}
	return "", err
}

// blobAt is the id of a project file in a commit, "" when it is not there.
func (r *FilesystemRepository) blobAt(commit, name string) (string, error) {
	path, err := r.gitPath(name)
	if err != nil || commit == "" {
		return "", err
	}
	out, err := r.git("ls-tree", commit, "--", path)
	fields := strings.Fields(string(out)) // mode, type, blob, path
	if err != nil || len(fields) < 3 {
		return "", err
	}
	return fields[2], nil
}

// gitPath is where a file of the project is, seen from the repository's root.
func (r *FilesystemRepository) gitPath(name string) (string, error) {
	path, err := r.ResolvePath(name)
	if err != nil {
		return "", err
	}
	return filepath.Rel(r.root, path)
}

func decodePlan(data, extras []byte) (*planning.Plan, error) {
	var p planning.Plan
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", PlanFile, err)
	}
	var x *taskExtras
	if extras != nil {
		var err error
		if x, err = parseTaskExtras(extras); err != nil {
			return nil, err
		}
	}
	return &p, attachTaskExtras(&p, x)
}

// unionLines joins logs: every line as often as the log that has it most. A
// line one log has twice stays twice, for `roady audit verify` to report.
func unionLines(logs ...[]byte) []byte {
	var out bytes.Buffer
	have := map[string]int{}
	for _, log := range logs {
		count := map[string]int{}
		for line := range bytes.Lines(log) {
			line = bytes.TrimRight(line, "\r\n")
			if len(line) == 0 {
				continue
			}
			if count[string(line)]++; count[string(line)] <= have[string(line)] {
				continue
			}
			have[string(line)]++
			out.Write(line)
			out.WriteByte('\n')
		}
	}
	return out.Bytes()
}

// withoutMarkers drops what git adds to a log in conflict: its marker lines, and
// the common version that some styles of conflict show too.
func withoutMarkers(log []byte) []byte {
	var out bytes.Buffer
	base := false
	for line := range bytes.Lines(log) {
		switch {
		case bytes.HasPrefix(line, []byte("|||||||")):
			base = true
		case bytes.HasPrefix(line, []byte("=======")):
			base = false
		case bytes.HasPrefix(line, []byte("<<<<<<<")), bytes.HasPrefix(line, []byte(">>>>>>>")), base:
		default:
			out.Write(line)
		}
	}
	return out.Bytes()
}

// Snapshot keeps the project's files as they are in the checkout, conflicts
// included. undo puts them back and removes any side file the merge added.
// state.json it touches only when that is still the merge's own, because
// otherwise what is there is another process's work.
func (r *FilesystemRepository) Snapshot() (undo func(ownState bool) error, err error) {
	before := map[string][]byte{}
	for _, name := range []string{PlanFile, TasksFile, ProjectsFile, StateFile, EventsFile} {
		data, err := r.readProjectFile(name)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		if err == nil {
			before[name] = data
		}
	}
	return func(ownState bool) error {
		var errs []error
		for _, name := range []string{TasksFile, ProjectsFile} {
			if _, had := before[name]; had {
				continue
			}
			path, err := r.ResolvePath(name)
			if err == nil {
				err = os.Remove(path)
			}
			if !os.IsNotExist(err) {
				errs = append(errs, err)
			}
		}
		for name, data := range before {
			if name == StateFile && !ownState {
				continue
			}
			path, err := r.ResolvePath(name)
			if err == nil && name == EventsFile {
				if now, readErr := r.readProjectFile(name); readErr == nil && bytes.Equal(now, data) {
					continue
				}
				err = r.WriteMergedLog(data) // keeps what was recorded since
			} else if err == nil {
				err = r.write(path, data)
			}
			errs = append(errs, err)
		}
		// The same content at another time: without this `git merge --abort`
		// takes it for a change. It is no loss when it fails.
		_, _ = r.git("update-index", "-q", "--refresh")
		return errors.Join(errs...)
	}, nil
}

// WriteMergedPlan writes plan.json and tasks.json over their conflicts, which
// SavePlan cannot read past.
func (r *FilesystemRepository) WriteMergedPlan(p *planning.Plan) error {
	path, err := r.ResolvePath(PlanFile)
	if err != nil {
		return err
	}
	extrasPath, err := r.ResolvePath(TasksFile)
	if err != nil {
		return err
	}
	return withFileLock(path, func() error {
		bare, extras := detachTaskExtras(p, nil)
		data, err := json.MarshalIndent(bare, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal plan: %w", err)
		}
		if _, err := writeTaskExtras(extrasPath, extras, r.write); err != nil {
			return err
		}
		return r.write(path, data)
	})
}

// WriteMergedProjects replaces a catalog that git could not merge by line.
func (r *FilesystemRepository) WriteMergedProjects(c *planning.ProjectCatalog) error {
	_, err := r.writeProjects(c, true)
	return err
}

// WriteMergedLog writes the audit log over its conflicts. An older roady
// records an event without the log's lock, so one may arrive while the file is
// replaced: what the old file gets after it was read goes to the new one.
func (r *FilesystemRepository) WriteMergedLog(log []byte) error {
	path, err := r.ResolvePath(EventsFile)
	if err != nil {
		return err
	}
	return withFileLock(path, func() (err error) {
		old, err := openOwn(path, os.O_RDONLY)
		if err != nil {
			return err
		}
		defer func() { _ = old.Close() }()
		now, err := io.ReadAll(old)
		if err != nil {
			return err
		}
		if err := r.write(path, unionLines(log, withoutMarkers(now))); err != nil {
			return err
		}
		late, err := io.ReadAll(old)
		if err != nil || len(late) == 0 {
			return err
		}
		f, err := openOwn(path, os.O_APPEND|os.O_WRONLY)
		if err != nil {
			return err
		}
		_, err = f.Write(late)
		return errors.Join(err, f.Close())
	})
}

// Unstaged reports whether a file has changes git has not been told about.
func (r *FilesystemRepository) Unstaged(name string) (bool, error) {
	path, err := r.gitPath(name)
	if err != nil {
		return false, err
	}
	for _, args := range [][]string{{"diff", "--name-only"}, {"ls-files", "--others", "--exclude-standard"}} {
		if out, err := r.git(append(args, "--", path)...); err != nil || len(out) > 0 {
			return true, err
		}
	}
	return false, nil
}

// copyState writes the state the worktrees share into the checkout. Saving it
// does that too, but goes on when it fails, and this copy will be committed.
func (r *FilesystemRepository) copyState() error {
	shared, _ := r.StateLocation()
	data, err := readOwn(shared)
	if err != nil {
		return err
	}
	path, err := r.ResolvePath(StateFile)
	if err != nil {
		return err
	}
	return r.write(path, data)
}

// StageMerged tells git that these files of the project are resolved. It leaves
// alone what git does not track, except a new tasks.json, and refuses a file
// that still has a conflict.
func (r *FilesystemRepository) StageMerged(names []string) error {
	var paths []string
	for _, name := range names {
		path, err := r.gitPath(name)
		if err != nil {
			return err
		}
		tracked, err := r.git("ls-files", "--", path)
		if err != nil {
			return err
		}
		if len(tracked) == 0 && name == TasksFile {
			// The merge has moved labels there out of plan.json. Nobody else's
			// file: Unstaged has refused one that was there before.
			if tracked, err = r.git("ls-files", "--others", "--exclude-standard", "--", path); err != nil {
				return err
			}
		}
		if len(tracked) == 0 {
			continue
		}
		if r.isMirror(name) {
			if err := r.copyState(); err != nil {
				return fmt.Errorf("write %s: %w", name, err)
			}
		}
		data, err := r.readProjectFile(name)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if hasMarkers(data) {
			return fmt.Errorf("%s still has a conflict: it could not be written", name)
		}
		paths = append(paths, path)
	}
	if len(paths) == 0 {
		return nil // without a path git would stage the whole repository
	}
	_, err := r.git(append([]string{"add", "--all", "--"}, paths...)...)
	return err
}
