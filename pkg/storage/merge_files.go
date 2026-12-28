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
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// MergeSides are the versions of something git could not merge. Base is the
// zero value when the sides have no common version.
type MergeSides[T any] struct{ Base, Ours, Theirs T }

// Unmerged is what a stopped git merge left in this project's directory.
type Unmerged struct {
	// Plan holds plan.json with tasks.json, when either needs merging.
	Plan  *MergeSides[*planning.Plan]
	State *MergeSides[*planning.ExecutionState]
	// Log is the audit log with the events of both sides.
	Log []byte
	// Files are the ones to resolve, Others the ones that need a person, both
	// by name.
	Files  []string
	Others []string
}

// ReadUnmerged reads both sides of a stopped merge from git. A file somebody
// already resolved by hand is taken as it is; one that a side deleted is for a
// person to decide.
func (r *FilesystemRepository) ReadUnmerged() (*Unmerged, error) {
	stages, err := r.unmergedStages()
	if err != nil {
		return nil, err
	}
	u := &Unmerged{}
	open := map[string]bool{}
	for name, blobs := range stages {
		switch name {
		case PlanFile, TasksFile, StateFile, EventsFile:
			u.Files = append(u.Files, name)
			if blobs[1] == "" || blobs[2] == "" {
				return nil, fmt.Errorf("%s was deleted on one side and changed on the other: keep or remove it yourself, then `git add` or `git rm` it", name)
			}
			if open[name], err = r.hasMarkers(name); err != nil {
				return nil, err
			}
		default:
			u.Others = append(u.Others, name)
		}
	}
	if len(u.Files) == 0 {
		return u, nil
	}
	if open[PlanFile] || open[TasksFile] {
		if u.Plan, err = r.planSides(stages, open); err != nil {
			return nil, err
		}
	}
	if open[StateFile] {
		if u.State, err = r.stateSides(stages[StateFile]); err != nil {
			return nil, err
		}
	}
	log, err := r.readProjectFile(EventsFile)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if open[EventsFile] {
		sides, err := r.readBlobs(EventsFile, stages[EventsFile])
		if err != nil {
			return nil, err
		}
		// The file in the checkout has what was recorded since git stopped.
		log = unionLines(sides.Ours, sides.Theirs, withoutMarkers(log))
	}
	u.Log = log
	return u, nil
}

// unmergedStages maps the project's unmerged files to their blobs: common
// version, ours, theirs.
func (r *FilesystemRepository) unmergedStages() (map[string][3]string, error) {
	base, err := filepath.Rel(r.root, r.ProjectBase())
	if err != nil {
		return nil, err
	}
	out, err := r.git("ls-files", "--unmerged", "-z", "--", base)
	if err != nil {
		return nil, fmt.Errorf("read the merge from git: %w", err)
	}
	stages := map[string][3]string{}
	for entry := range strings.SplitSeq(string(out), "\x00") {
		meta, path, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta) // mode, blob, stage
		if !ok || len(fields) != 3 || filepath.Dir(filepath.FromSlash(path)) != base {
			continue // a sub-project resolves its own files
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
		return nil, fmt.Errorf("git %s: %s", args[0], line)
	}
	return out, err
}

func (r *FilesystemRepository) hasMarkers(name string) (bool, error) {
	data, err := r.readProjectFile(name)
	return bytes.HasPrefix(data, []byte("<<<<<<< ")) || bytes.Contains(data, []byte("\n<<<<<<< ")), err
}

func (r *FilesystemRepository) readProjectFile(name string) ([]byte, error) {
	path, err := r.ResolvePath(name)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path) // #nosec G304 -- Path is resolved and validated via ResolvePath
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
func (r *FilesystemRepository) mergedCommits() (commits [3]string, ok bool) {
	commit := func(name string) string {
		out, err := r.git("rev-parse", "--quiet", "--verify", name+"^{commit}")
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	commits[1] = commit("HEAD")
	if other := commit("MERGE_HEAD"); other != "" {
		base, _ := r.git("merge-base", commits[1], other) // none when the histories share nothing
		return [3]string{strings.TrimSpace(string(base)), commits[1], other}, true
	}
	for _, name := range []string{"REBASE_HEAD", "CHERRY_PICK_HEAD"} {
		if other := commit(name); other != "" {
			return [3]string{commit(name + "^"), commits[1], other}, true
		}
	}
	if other := commit("REVERT_HEAD"); other != "" {
		return [3]string{other, commits[1], commit("REVERT_HEAD^")}, true
	}
	return commits, false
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

// planSides reads plan.json and tasks.json together, because a task is in both.
// Git may have merged one of them by itself; its versions are then in the
// commits.
func (r *FilesystemRepository) planSides(stages map[string][3]string, open map[string]bool) (*MergeSides[*planning.Plan], error) {
	read := func(name string) (MergeSides[[]byte], error) {
		if open[name] {
			return r.readBlobs(name, stages[name])
		}
		if _, byHand := stages[name]; !byHand {
			if commits, ok := r.mergedCommits(); ok {
				var blobs [3]string
				var err error
				for i, c := range commits {
					if blobs[i], err = r.blobAt(c, name); err != nil {
						return MergeSides[[]byte]{}, err
					}
				}
				return r.readBlobs(name, blobs)
			}
		}
		data, err := r.readProjectFile(name)
		if err != nil && !os.IsNotExist(err) {
			return MergeSides[[]byte]{}, err
		}
		return MergeSides[[]byte]{data, data, data}, nil
	}
	plans, err := read(PlanFile)
	if err != nil {
		return nil, err
	}
	extras, err := read(TasksFile)
	if err != nil {
		return nil, err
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

// stateSides takes the state every worktree shares for ours: the file in the
// checkout is only its mirror.
func (r *FilesystemRepository) stateSides(blobs [3]string) (*MergeSides[*planning.ExecutionState], error) {
	raw, err := r.readBlobs(StateFile, blobs)
	if err != nil {
		return nil, err
	}
	if path, shared := r.StateLocation(); shared {
		data, err := os.ReadFile(path) // #nosec G304 -- resolved by the repository
		if err == nil {
			raw.Ours = data
		} else if !os.IsNotExist(err) {
			return nil, err
		}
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

// withoutMarkers drops the lines git puts between the versions of a conflict.
func withoutMarkers(log []byte) []byte {
	var out bytes.Buffer
	for line := range bytes.Lines(log) {
		marker := false
		for _, m := range []string{"<<<<<<<", "|||||||", "=======", ">>>>>>>"} {
			marker = marker || bytes.HasPrefix(line, []byte(m))
		}
		if !marker {
			out.Write(line)
		}
	}
	return out.Bytes()
}

// WriteMergedPlan writes plan.json and tasks.json over their conflicts, which
// SavePlan cannot read past. undo puts back what was there.
func (r *FilesystemRepository) WriteMergedPlan(p *planning.Plan) (undo func() error, err error) {
	path, err := r.ResolvePath(PlanFile)
	if err != nil {
		return nil, err
	}
	extrasPath, err := r.ResolvePath(TasksFile)
	if err != nil {
		return nil, err
	}
	err = withFileLock(path, func() error {
		previous, err := os.ReadFile(path) // #nosec G304 -- resolved by the repository
		if err != nil {
			return err
		}
		bare, extras := detachTaskExtras(p, nil)
		data, err := json.MarshalIndent(bare, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal plan: %w", err)
		}
		undoExtras, err := writeTaskExtras(extrasPath, extras, r.write)
		if err != nil {
			return err
		}
		if err := r.write(path, data); err != nil {
			return errors.Join(err, undoExtras())
		}
		undo = func() error { return errors.Join(r.write(path, previous), undoExtras()) }
		return nil
	})
	return undo, err
}

// WriteMergedLog writes the audit log over its conflicts. Recording an event
// takes no lock, so one may arrive while the file is replaced: what the old
// file gets after it was read goes to the new one.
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

// StageMerged tells git that the project's files are resolved. It leaves alone
// what git does not track, and refuses a file that still has a conflict.
func (r *FilesystemRepository) StageMerged() error {
	args := []string{"add", "--all", "--"}
	for _, name := range []string{PlanFile, TasksFile, StateFile, EventsFile} {
		path, err := r.gitPath(name)
		if err != nil {
			return err
		}
		tracked, err := r.git("ls-files", "--", path)
		if err != nil {
			return err
		}
		if len(tracked) == 0 {
			continue
		}
		open, err := r.hasMarkers(name)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if open {
			return fmt.Errorf("%s still has a conflict: it could not be written", name)
		}
		args = append(args, path)
	}
	_, err := r.git(args...)
	return err
}
