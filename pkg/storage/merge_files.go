package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
	// Events is the audit log with the lines of both sides.
	Events []byte
	// Files are the ones the fields above cover, Others the ones that need a
	// person, both by name.
	Files  []string
	Others []string
}

// ReadUnmerged reads both sides of a stopped merge from git's index. A file
// somebody already resolved by hand is taken as it is.
func (r *FilesystemRepository) ReadUnmerged() (*Unmerged, error) {
	stages, err := r.unmergedStages()
	if err != nil {
		return nil, err
	}
	u := &Unmerged{}
	open := map[string]bool{}
	for name := range stages {
		switch name {
		case PlanFile, TasksFile, StateFile, EventsFile:
			u.Files = append(u.Files, name)
			if open[name], err = r.hasMarkers(name); err != nil {
				return nil, err
			}
		default:
			u.Others = append(u.Others, name)
		}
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
	if open[EventsFile] {
		s, err := r.readSides(EventsFile, stages[EventsFile])
		if err != nil {
			return nil, err
		}
		u.Events = unionLines(s.Ours, s.Theirs)
	}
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
		return nil, fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(exit.Stderr)))
	}
	return out, err
}

func (r *FilesystemRepository) hasMarkers(name string) (bool, error) {
	data, err := r.readProjectFile(name)
	if os.IsNotExist(err) {
		return true, nil // deleted on one side; readSides says so
	}
	return bytes.HasPrefix(data, []byte("<<<<<<< ")) || bytes.Contains(data, []byte("\n<<<<<<< ")), err
}

func (r *FilesystemRepository) readProjectFile(name string) ([]byte, error) {
	path, err := r.ResolvePath(name)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path) // #nosec G304 -- Path is resolved and validated via ResolvePath
}

func (r *FilesystemRepository) readSides(name string, blobs [3]string) (MergeSides[[]byte], error) {
	var s MergeSides[[]byte]
	if blobs[1] == "" || blobs[2] == "" {
		return s, fmt.Errorf("%s was deleted on one side and changed on the other: keep or remove it yourself, then `git add` or `git rm` it", name)
	}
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

// planSides reads plan.json and tasks.json together. When only one of them is
// open, the other is the same on every side.
func (r *FilesystemRepository) planSides(stages map[string][3]string, open map[string]bool) (*MergeSides[*planning.Plan], error) {
	read := func(name string) (MergeSides[[]byte], error) {
		if open[name] {
			return r.readSides(name, stages[name])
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
	raw, err := r.readSides(StateFile, blobs)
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

// unionLines is what merge=union does for the audit log, without the lines
// both sides have twice.
func unionLines(ours, theirs []byte) []byte {
	var out bytes.Buffer
	seen := map[string]bool{}
	for _, side := range [][]byte{ours, theirs} {
		for line := range bytes.Lines(side) {
			line = bytes.TrimRight(line, "\r\n")
			if len(line) == 0 || seen[string(line)] {
				continue
			}
			seen[string(line)] = true
			out.Write(line)
			out.WriteByte('\n')
		}
	}
	return out.Bytes()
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
		undo, err := writeTaskExtras(extrasPath, extras, r.write)
		if err != nil {
			return err
		}
		if err := r.write(path, data); err != nil {
			return errors.Join(err, undo())
		}
		return nil
	})
}

// WriteMergedEvents writes the audit log over its conflicts.
func (r *FilesystemRepository) WriteMergedEvents(data []byte) error {
	path, err := r.ResolvePath(EventsFile)
	if err != nil {
		return err
	}
	return withFileLock(path, func() error { return r.write(path, data) })
}

// StageMerged tells git that these files of the project are resolved.
func (r *FilesystemRepository) StageMerged(names []string) error {
	args := []string{"add", "--"}
	for _, name := range names {
		path, err := r.ResolvePath(name)
		if err != nil {
			return err
		}
		if _, err := os.Stat(path); err != nil {
			continue
		}
		rel, err := filepath.Rel(r.root, path)
		if err != nil {
			return err
		}
		args = append(args, rel)
	}
	_, err := r.git(args...)
	return err
}
