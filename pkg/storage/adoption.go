package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/domain/spec"
)

var separatePlanName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// AdoptionPlan holds the files of an input plan, including its effective
// execution state and its original audit bytes.
type AdoptionPlan struct {
	Spec    *spec.ProductSpec
	Lock    *spec.ProductSpec
	Plan    *planning.Plan
	State   *planning.ExecutionState
	Policy  *domain.PolicyConfig
	Catalog *planning.ProjectCatalog
	Log     []byte
	Retired []string // files of old releases that go with the folder
}

// Adoption reads the inputs for a migration and can publish its result once.
type Adoption struct {
	Root    AdoptionPlan
	Sources map[string]AdoptionPlan

	repo        *FilesystemRepository
	names       []string
	snapshot    map[string]adoptionFile
	sourceState map[string]string
}

func (r *FilesystemRepository) ReadAdoption(ctx context.Context, names []string) (*Adoption, error) {
	a := &Adoption{repo: r, Sources: map[string]AdoptionPlan{}, snapshot: map[string]adoptionFile{}, sourceState: map[string]string{}}
	found, err := r.separatePlans(true)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		names = found
	}
	for _, name := range names {
		if !slices.Contains(found, name) {
			return nil, fmt.Errorf("%q does not name a separate plan", name)
		}
	}
	if len(names) == 0 {
		return a, nil
	}
	if err := a.checkGit(ctx); err != nil {
		return nil, err
	}
	if err := a.checkDirectories(); err != nil {
		return nil, err
	}
	if a.Root, err = a.readPlan(r, false); err != nil {
		return nil, fmt.Errorf("root plan: %w", err)
	}
	if _, shared := r.StateLocation(); !shared && a.snapshot[r.sharedStateFile()].exists {
		return nil, fmt.Errorf("the root plan has dormant shared execution state. Reconcile it with state.json before adopting")
	}
	for _, name := range names {
		if _, seen := a.Sources[name]; seen {
			continue
		}
		if err := a.readSource(ctx, name); err != nil {
			return nil, fmt.Errorf("separate plan %q: %w", name, err)
		}
		a.names = append(a.names, name)
	}
	return a, nil
}

func (a *Adoption) git(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	base := []string{"--no-optional-locks", "-c", "core.fsmonitor=false"}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	cmd.Dir = a.repo.root
	cmd.Env = append(cmd.Environ(), "GIT_NO_LAZY_FETCH=1")
	return cmd.Output()
}

func (a *Adoption) checkGit(ctx context.Context, locks ...string) error {
	head, dirty, err := a.repo.roadyRevision(ctx, locks...)
	if err != nil {
		return err
	}
	if head == nil || dirty == nil {
		return fmt.Errorf("adoption requires a git repository with committed separate plans")
	}
	path, err := a.git(ctx, "rev-parse", "--path-format=absolute", "--git-path", "MERGE_HEAD")
	if err != nil {
		return err
	}
	if _, err := os.Lstat(strings.TrimSpace(string(path))); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("finish the merge before running roady project adopt")
	}
	unmerged, err := a.git(ctx, "ls-files", "--unmerged")
	if err != nil {
		return err
	}
	if len(unmerged) > 0 {
		return fmt.Errorf("resolve the unmerged files before running roady project adopt")
	}
	if *dirty {
		return fmt.Errorf(".roady has uncommitted changes; commit them before running roady project adopt")
	}
	worktrees, err := a.git(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}
	if strings.Count(string(worktrees), "\nworktree ") > 0 {
		return fmt.Errorf("adoption requires one git worktree so shared execution state can be moved safely")
	}
	return nil
}

func (a *Adoption) checkDirectories() error {
	_, top, ok := gitCommonDir(a.repo.root)
	if !ok || canonical(a.repo.root) != canonical(top) {
		return fmt.Errorf("run roady project adopt at the git repository root")
	}
	for _, path := range []string{a.repo.ProjectBase(), filepath.Join(a.repo.ProjectBase(), ProjectsDir)} {
		if err := adoptionDirectory(path); err != nil {
			return err
		}
	}
	return nil
}

func adoptionDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return notAdoptionDirectory(path)
	}
	return nil
}

func (a *Adoption) readSource(ctx context.Context, name string) error {
	if !separatePlanName.MatchString(name) || name == ProjectsDir {
		return fmt.Errorf("invalid separate plan name")
	}
	if err := planning.RefusePrivate("separate plan name", []byte(name)); err != nil {
		return err
	}
	r := adoptionSource(a.repo, name)
	retired, err := a.checkSeparateArtifacts(ctx, name)
	if err != nil {
		return err
	}
	for _, file := range retired {
		if err := a.capture(filepath.Join(r.ProjectBase(), file)); err != nil {
			return err
		}
	}
	ignored, err := a.git(ctx, "ls-files", "--others", "--ignored", "--exclude-standard", "--", filepath.Join(RoadyDir, ProjectsDir, name))
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(ignored)) {
		// These two go into the repository's own files whole.
		if file := filepath.Base(strings.TrimSpace(line)); file != EventsFile && file != StateFile {
			return fmt.Errorf("git ignores %q in it, so it would be lost. Move it elsewhere before adopting", file)
		}
	}
	private, err := OpenPrivateReadOnly(r)
	if err != nil {
		return fmt.Errorf("cannot check for private tasks: %w", err)
	}
	if private != nil {
		return fmt.Errorf("there is a private task store for this separate plan. Preserve those tasks outside the plan before adopting")
	}
	files, err := a.readPlan(r, true)
	if err != nil {
		return err
	}
	path, shared := r.StateLocation()
	if shared && a.snapshot[path].exists {
		a.sourceState[name] = path
	}
	if !shared {
		if dormant := r.sharedStateFile(); dormant != "" && a.snapshot[dormant].exists {
			return fmt.Errorf("there is dormant shared execution state. Reconcile it with state.json before adopting")
		}
	}
	files.Retired = retired
	a.Sources[name] = files
	return nil
}

// retiredFiles were written by releases before 0.25 and are read by none since.
var retiredFiles = []string{"usage.json", "webhooks.yaml", "deadletters.jsonl", "rates.yaml", "time_entries.yaml"}

// checkSeparateArtifacts refuses a folder with files adoption cannot translate,
// before the folder is removed. It returns the retired ones git has a copy of.
func (a *Adoption) checkSeparateArtifacts(ctx context.Context, name string) ([]string, error) {
	dir := adoptionSource(a.repo, name).ProjectBase()
	if err := adoptionDirectory(dir); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var retired []string
	for _, entry := range entries {
		file := entry.Name()
		switch {
		case slices.Contains(projectFiles, file) || file == ProjectsFile:
		case !slices.Contains(retiredFiles, file) || !entry.Type().IsRegular():
			return nil, fmt.Errorf("roady does not know %q in it. Move it elsewhere and commit before adopting", file)
		default:
			if _, err := a.git(ctx, "ls-files", "--error-unmatch", "--", filepath.Join(RoadyDir, ProjectsDir, name, file)); err != nil {
				return nil, fmt.Errorf("%q in it is not in git and would be lost. Commit it or move it elsewhere before adopting", file)
			}
			retired = append(retired, file)
		}
	}
	return retired, nil
}

func adoptionSource(root *FilesystemRepository, name string) *FilesystemRepository {
	r := NewFilesystemRepository(root.root)
	r.adoptionDir = filepath.Join(root.ProjectBase(), ProjectsDir, name)
	return r
}

func (a *Adoption) readPlan(r *FilesystemRepository, required bool) (AdoptionPlan, error) {
	var out AdoptionPlan
	if err := a.capturePlanFiles(r); err != nil {
		return out, err
	}
	var err error
	if out.Plan, err = r.LoadPlan(); err != nil {
		return out, err
	}
	if out.Spec, err = r.LoadSpec(); err != nil && (!errors.Is(err, fs.ErrNotExist) || out.Plan != nil || required) {
		return out, err
	}
	if out.Plan == nil {
		if a.snapshot[filepath.Join(r.ProjectBase(), TasksFile)].exists {
			return out, fmt.Errorf("plan.json is missing but tasks.json is present")
		}
		if required {
			out.Plan = &planning.Plan{Tasks: []planning.Task{}}
		}
	}
	if out.Lock, err = r.LoadSpecLock(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return out, err
	}
	if out.State, err = r.LoadState(); err != nil {
		return out, err
	}
	if out.Policy, err = r.LoadPolicy(); err != nil {
		return out, err
	}
	if out.Catalog, err = r.LoadProjects(); err != nil {
		return out, err
	}
	out.Log = a.snapshot[filepath.Join(r.ProjectBase(), EventsFile)].data
	if required && (len(out.Catalog.Projects) > 0 || len(out.Catalog.Milestones) > 0 || len(out.Catalog.Tasks) > 0) {
		return out, fmt.Errorf("this separate plan already has a project catalog; settle its assignments before adopting")
	}
	return out, nil
}

func (a *Adoption) capturePlanFiles(r *FilesystemRepository) error {
	for _, name := range append(append([]string{}, projectFiles...), ProjectsFile) {
		if err := a.capture(filepath.Join(r.ProjectBase(), name)); err != nil {
			return err
		}
	}
	if path := r.sharedStateFile(); path != "" {
		if err := checkSharedAdoptionDirectory(path); err != nil {
			return err
		}
		return a.capture(path)
	}
	return nil
}

func checkSharedAdoptionDirectory(path string) error {
	parent := filepath.Dir(path)
	for {
		_, err := os.Lstat(parent)
		if !errors.Is(err, fs.ErrNotExist) {
			if err != nil {
				return err
			}
			break
		}
		parent = filepath.Dir(parent)
	}
	if canonical(parent) != parent {
		return fmt.Errorf("shared state directory %s uses a symbolic link. Restore an ordinary directory before adopting", parent)
	}
	return adoptionDirectory(parent)
}

func (a *Adoption) capture(path string) error {
	file, err := readAdoptionFile(path)
	if err != nil {
		return err
	}
	a.snapshot[path] = file
	return nil
}
