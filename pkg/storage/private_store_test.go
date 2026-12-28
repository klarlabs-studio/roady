package storage_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/felixgeelhaar/roady/pkg/domain"
	"github.com/felixgeelhaar/roady/pkg/domain/events"
	"github.com/felixgeelhaar/roady/pkg/domain/planning"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// dataDir gives the test a user's data directory of its own.
func dataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	t.Setenv("LOCALAPPDATA", dir)
	return filepath.Join(dir, "roady", "private")
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...) // #nosec G204 -- fixed test commands
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// clone is a repository with a roady project and, unless "", the remote origin.
func clone(t *testing.T, origin string) *storage.FilesystemRepository {
	t.Helper()
	root := t.TempDir()
	git(t, root, "init", "-q")
	if origin != "" {
		git(t, root, "remote", "add", "origin", origin)
	}
	repo := storage.NewFilesystemRepository(root)
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	return repo
}

func create(t *testing.T, repo *storage.FilesystemRepository) *storage.FilesystemRepository {
	t.Helper()
	private, err := storage.CreatePrivate(repo)
	if err != nil {
		t.Fatal(err)
	}
	return private
}

func addPrivate(t *testing.T, repo *storage.FilesystemRepository, id string) {
	t.Helper()
	if err := create(t, repo).SavePlan(&planning.Plan{ID: "p", Tasks: []planning.Task{{ID: id, Title: "Secret"}}}); err != nil {
		t.Fatal(err)
	}
}

// sees returns the ids of the private tasks a clone finds.
func sees(t *testing.T, repo *storage.FilesystemRepository) string {
	t.Helper()
	private, err := storage.OpenPrivate(repo)
	if err != nil {
		t.Fatal(err)
	}
	if private == nil {
		return ""
	}
	plan, err := private.LoadPlan()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	if plan != nil {
		for _, task := range plan.Tasks {
			ids = append(ids, task.ID)
		}
	}
	return strings.Join(ids, " ")
}

func TestClonesOfOneRemoteShareTheirPrivateTasks(t *testing.T) {
	dir := dataDir(t)
	const url = "git@github.com:Acme/app.git"
	addPrivate(t, clone(t, url), privateID)
	if got := sees(t, clone(t, url)); got != privateID {
		t.Errorf("another clone sees %q", got)
	}
	if got := sees(t, clone(t, "")); got != "" {
		t.Errorf("a repository without a remote sees %q", got)
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s can be read by others: %v", path, info.Mode())
		}
		if !d.IsDir() {
			data, err := os.ReadFile(path) // #nosec G304 -- test directory
			if err != nil || strings.Contains(string(data), "s3cret") {
				t.Errorf("%s holds the token: %v", path, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ignore, err := os.ReadFile(filepath.Join(dir, ".gitignore")); err != nil || strings.TrimSpace(string(ignore)) != "*" { // #nosec G304 -- test directory
		t.Errorf("a home directory kept in git would publish them: %q %v", ignore, err)
	}
}

func TestWorktreesAndSubProjects(t *testing.T) {
	dataDir(t)
	repo := clone(t, "")
	addPrivate(t, repo, privateID)
	git(t, repo.Root(), "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "x")
	tree := filepath.Join(t.TempDir(), "tree")
	git(t, repo.Root(), "worktree", "add", "-q", tree)
	if got := sees(t, storage.NewFilesystemRepository(tree)); got != privateID {
		t.Errorf("a worktree sees %q", got)
	}
	sub, err := storage.NewFilesystemRepositoryForProject(repo.Root(), "docs")
	if err != nil {
		t.Fatal(err)
	}
	if got := sees(t, sub); got != "" {
		t.Errorf("a sub-project sees %q of the main one", got)
	}
	shared := clone(t, "git@github.com:Acme/app.git")
	addPrivate(t, shared, "private-00000001")
	if sub, err = storage.NewFilesystemRepositoryForProject(shared.Root(), "docs"); err != nil {
		t.Fatal(err)
	}
	if got := sees(t, sub); got != "" {
		t.Errorf("a sub-project sees %q through the remote", got)
	}
	// Moved on disk, a repository without a remote is still the same.
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(repo.Root(), moved); err != nil {
		t.Fatal(err)
	}
	if got := sees(t, storage.NewFilesystemRepository(moved)); got != privateID {
		t.Errorf("moved, it sees %q", got)
	}
}

// Never silently and never "no tasks": the person hears where they are.
func TestAChangedRemoteIsSaidAndOffered(t *testing.T) {
	const before, after = "git@github.com:old/app.git", "git@github.com:new/app.git"
	for name, tc := range map[string]struct{ from, to string }{
		"moved to another owner": {before, after},
		"a remote added later":   {"", after},
		"the remote removed":     {before, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dataDir(t)
			repo, other := clone(t, tc.from), clone(t, tc.from)
			addPrivate(t, repo, privateID)
			if tc.from != "" && sees(t, other) != privateID {
				t.Fatal("the second clone does not see them")
			}
			setOrigin(t, repo, tc.from, tc.to)
			for _, open := range []func(*storage.FilesystemRepository) (*storage.FilesystemRepository, error){storage.OpenPrivate, storage.CreatePrivate} {
				_, err := open(repo)
				var elsewhere *storage.PrivateElsewhereError
				if !errors.As(err, &elsewhere) || strings.Contains(err.Error(), "\n") {
					t.Fatalf("want one line that says so, got %v", err)
				}
				for _, remote := range []string{tc.from, tc.to} {
					if remote != "" && !strings.Contains(err.Error(), remote) {
						t.Errorf("%q does not name %s", err, remote)
					}
				}
			}
			if err := storage.MovePrivate(repo); err != nil {
				t.Fatal(err)
			}
			if got := sees(t, repo); got != privateID {
				t.Errorf("after the move it sees %q", got)
			}
			if tc.from == "" {
				return
			}
			// The second clone still has the old remote, and hears it as well.
			if _, err := storage.OpenPrivate(other); err == nil {
				t.Error("the second clone is told nothing")
			}
			setOrigin(t, other, tc.from, tc.to)
			if tc.to != "" && sees(t, other) != privateID {
				t.Error("with the new remote the second clone does not see them")
			}
		})
	}
}

func setOrigin(t *testing.T, repo *storage.FilesystemRepository, from, to string) {
	t.Helper()
	switch {
	case to == "":
		git(t, repo.Root(), "remote", "remove", "origin")
	case from == "":
		git(t, repo.Root(), "remote", "add", "origin", to)
	default:
		git(t, repo.Root(), "remote", "set-url", "origin", to)
	}
}

func TestLeavingTheOldPrivateTasksBehind(t *testing.T) {
	dataDir(t)
	const old, fork = "git@github.com:old/app.git", "git@github.com:me/app.git"
	repo, other := clone(t, old), clone(t, old)
	addPrivate(t, repo, privateID)
	setOrigin(t, repo, old, fork)
	if _, err := storage.LeavePrivate(repo); err != nil {
		t.Fatal(err)
	}
	if got := sees(t, repo); got != "" {
		t.Errorf("sees %q", got)
	}
	addPrivate(t, repo, "private-00000001")
	if sees(t, repo) != "private-00000001" || sees(t, other) != privateID {
		t.Errorf("%q and %q", sees(t, repo), sees(t, other))
	}
}

func TestMovingNeverMixesTwoProjects(t *testing.T) {
	dataDir(t)
	const old, taken = "git@github.com:old/app.git", "git@github.com:new/app.git"
	repo, there := clone(t, old), clone(t, taken)
	addPrivate(t, repo, privateID)
	addPrivate(t, there, "private-00000001")
	setOrigin(t, repo, old, taken)
	if _, err := storage.OpenPrivate(repo); err == nil {
		t.Error("two sets of private tasks, and nothing said")
	}
	if err := storage.MovePrivate(repo); err == nil {
		t.Error("moved onto the tasks that are there")
	}
	if _, err := storage.LeavePrivate(repo); err != nil {
		t.Fatal(err)
	}
	if got := sees(t, repo); got != "private-00000001" {
		t.Errorf("sees %q", got)
	}
}

func TestWhichRemoteCounts(t *testing.T) {
	dataDir(t)
	repo := clone(t, "")
	git(t, repo.Root(), "remote", "add", "work", "git@github.com:Acme/app.git")
	addPrivate(t, repo, privateID)
	if got := sees(t, clone(t, "git@github.com:Acme/app.git")); got != privateID {
		t.Errorf("the only remote does not count: %q", got)
	}
	several := clone(t, "")
	git(t, several.Root(), "remote", "add", "work", "git@github.com:Acme/app.git")
	git(t, several.Root(), "remote", "add", "fork", "git@github.com:me/app.git")
	if private, err := storage.OpenPrivate(several); private != nil || err != nil {
		t.Errorf("nothing private was ever here: %v %v", private, err)
	}
	if _, err := storage.CreatePrivate(several); err == nil || !strings.Contains(err.Error(), "git remote rename") {
		t.Errorf("want a question, got %v", err)
	}
	git(t, several.Root(), "remote", "add", "origin", "git@github.com:Acme/app.git")
	if got := sees(t, several); got != privateID {
		t.Errorf("origin does not win: %q", got)
	}
}

func TestWithoutAPlaceForPrivateTasks(t *testing.T) {
	outside := storage.NewFilesystemRepository(t.TempDir())
	dataDir(t)
	if private, err := storage.OpenPrivate(outside); private != nil || err != nil {
		t.Errorf("outside git: %v %v", private, err)
	}
	if _, err := storage.CreatePrivate(outside); err == nil || !strings.Contains(err.Error(), "git") {
		t.Errorf("outside git: %v", err)
	}

	repo := clone(t, "")
	for _, name := range []string{"XDG_DATA_HOME", "LOCALAPPDATA", "HOME", "USERPROFILE"} {
		t.Setenv(name, "")
	}
	if private, err := storage.OpenPrivate(repo); private != nil || err != nil {
		t.Errorf("no home: %v %v", private, err)
	}
	if _, err := storage.CreatePrivate(repo); err == nil {
		t.Error("no home: created somewhere")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", file)
	t.Setenv("LOCALAPPDATA", file)
	if private, err := storage.OpenPrivate(repo); private != nil || err != nil {
		t.Errorf("no directory: %v %v", private, err)
	}
	if _, err := storage.CreatePrivate(repo); err == nil {
		t.Error("no directory: created somewhere")
	}
}

func TestAStoreThatCannotBeTrustedIsNotRead(t *testing.T) {
	entry := func(t *testing.T) (*storage.FilesystemRepository, string) {
		dataDir(t)
		repo := clone(t, "")
		addPrivate(t, repo, privateID)
		return repo, create(t, repo).ProjectBase()
	}
	for name, spoil := range map[string]func(dir string) error{
		"a later format": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "project.json"), []byte(`{"format":99}`), 0o600)
		},
		"not JSON": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "project.json"), []byte(`<<<<`), 0o600)
		},
	} {
		repo, dir := entry(t)
		if err := spoil(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := storage.OpenPrivate(repo); err == nil {
			t.Errorf("%s: read", name)
		}
		if _, err := storage.CreatePrivate(repo); err == nil {
			t.Errorf("%s: written to", name)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	for _, name := range []string{"", "plan.json"} {
		repo, dir := entry(t)
		if err := os.Chmod(filepath.Join(dir, name), 0o755); err != nil { // #nosec G302 -- the case under test
			t.Fatal(err)
		}
		if _, err := storage.OpenPrivate(repo); err == nil || !strings.Contains(err.Error(), "chmod -R go-rwx") {
			t.Errorf("%q can be read by others: %v", name, err)
		}
	}
}

func TestTwoProcessesCreateOneEntry(t *testing.T) {
	dir := dataDir(t)
	const url = "git@github.com:Acme/app.git"
	repos := []*storage.FilesystemRepository{clone(t, url), clone(t, url), clone(t, url), clone(t, url)}
	var wg sync.WaitGroup
	for _, repo := range repos {
		wg.Go(func() {
			if _, err := storage.CreatePrivate(repo); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	entries, err := filepath.Glob(filepath.Join(dir, "*", "project.json"))
	if err != nil || len(entries) != 1 {
		t.Errorf("%v %v", entries, err)
	}
}

// The store takes what the guard refuses in the repository, and nothing of it
// ends up there.
func TestThePrivateRepositoryKeepsEverythingToItself(t *testing.T) {
	dataDir(t)
	repo := clone(t, "")
	if err := repo.SavePolicy(&domain.PolicyConfig{MaxWIP: 7}); err != nil {
		t.Fatal(err)
	}
	addPrivate(t, repo, privateID)
	private := create(t, repo)
	state := planning.NewExecutionState("p")
	state.SetTaskStatus(privateID, planning.StatusInProgress)
	if err := private.SaveState(state); err != nil {
		t.Fatal(err)
	}
	if err := private.RecordEvent(domain.Event{ID: "1", Action: "task.started", Metadata: map[string]any{"task_id": privateID}}); err != nil {
		t.Fatal(err)
	}
	log, err := private.EventStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append(&events.BaseEvent{ID: "2", Type: "task.started", AggregateID_: privateID}); err != nil {
		t.Fatal(err)
	}
	if got, err := private.LoadState(); err != nil || got.GetTaskStatus(privateID) != planning.StatusInProgress {
		t.Errorf("%+v %v", got, err)
	}
	if !private.IsPrivate() || repo.IsPrivate() || private.Root() != repo.Root() {
		t.Error("which one is private, and where its checks run")
	}
	if policy, err := private.LoadPolicy(); err != nil || policy.MaxWIP != 7 {
		t.Errorf("the project's policy does not count: %+v %v", policy, err)
	}
	if err := private.SavePolicy(&domain.PolicyConfig{}); err == nil {
		t.Error("a policy of its own")
	}
	err = filepath.WalkDir(repo.Root(), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path) // #nosec G304 -- test directory
		if strings.Contains(string(data), privateID) || strings.Contains(string(data), "Secret") {
			t.Errorf("%s names it", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A copied folder brings the pointer along. With another remote it is another
// project, and must not end up with the tasks of the first.
func TestACopyWithAnotherRemote(t *testing.T) {
	dataDir(t)
	const first, second = "git@github.com:Acme/app.git", "git@github.com:Acme/other.git"
	repo := clone(t, first)
	addPrivate(t, repo, privateID)
	root := filepath.Join(t.TempDir(), "copy")
	if err := os.CopyFS(root, os.DirFS(repo.Root())); err != nil {
		t.Fatal(err)
	}
	copied := storage.NewFilesystemRepository(root)
	if got := sees(t, copied); got != privateID {
		t.Errorf("with the same remote the copy sees %q", got)
	}
	setOrigin(t, copied, first, second)
	for _, open := range []func(*storage.FilesystemRepository) (*storage.FilesystemRepository, error){storage.OpenPrivate, storage.CreatePrivate} {
		private, err := open(copied)
		if private != nil || err == nil || !strings.Contains(err.Error(), "git@github.com:Acme/app.git") || !strings.Contains(err.Error(), "git@github.com:Acme/other.git") {
			t.Errorf("want one line with both addresses, got %v %v", private, err)
		}
	}
	if _, err := storage.LeavePrivate(copied); err != nil {
		t.Fatal(err)
	}
	addPrivate(t, copied, "private-00000001")
	if sees(t, copied) != "private-00000001" || sees(t, repo) != privateID {
		t.Errorf("shared: %q and %q", sees(t, copied), sees(t, repo))
	}
}

// Without a remote the name is all a person has to tell the entries apart.
func TestAnEntryKnowsTheNameOfItsProject(t *testing.T) {
	dataDir(t)
	repo := clone(t, "")
	raw, err := os.ReadFile(filepath.Join(create(t, repo).ProjectBase(), "project.json")) // #nosec G304 -- test directory
	if err != nil || !strings.Contains(string(raw), `"name": "`+filepath.Base(repo.Root())+`"`) {
		t.Errorf("%s %v", raw, err)
	}
}

func pointerOf(repo *storage.FilesystemRepository, base string) string {
	return filepath.Join(repo.Root(), ".git", "roady", filepath.FromSlash(base), "private")
}

// Taken as "no pointer", one that cannot be read would hide a changed remote.
func TestAPointerThatCannotBeReadIsReported(t *testing.T) {
	for name, spoil := range map[string]func(path string) error{
		"a link": func(path string) error {
			other := path + ".other"
			return errors.Join(os.Rename(path, other), os.Symlink(filepath.Base(other), path))
		},
		"a directory": func(path string) error { return errors.Join(os.Remove(path), os.Mkdir(path, 0o700)) },
		"other text":  func(path string) error { return os.WriteFile(path, []byte("../../elsewhere\n"), 0o600) },
	} {
		dataDir(t)
		repo := clone(t, "git@github.com:Acme/app.git")
		addPrivate(t, repo, privateID)
		if err := spoil(pointerOf(repo, ".roady")); err != nil {
			t.Fatal(err)
		}
		if _, err := storage.OpenPrivate(repo); err == nil {
			t.Errorf("%s: opened", name)
		}
		if _, err := storage.CreatePrivate(repo); err == nil {
			t.Errorf("%s: created", name)
		}
	}
}

func TestAPointerCountsForItsOwnProjectOnly(t *testing.T) {
	dataDir(t)
	repo := clone(t, "")
	addPrivate(t, repo, privateID)
	sub, err := storage.NewFilesystemRepositoryForProject(repo.Root(), "docs")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(pointerOf(repo, ".roady")) // #nosec G304 -- test directory
	if err != nil {
		t.Fatal(err)
	}
	path := pointerOf(repo, ".roady/projects/docs")
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, raw, 0o600)); err != nil {
		t.Fatal(err)
	}
	if got := sees(t, sub); got != "" {
		t.Errorf("the sub-project sees %q", got)
	}
}

func TestNoMoveOntoAnEntryThatCannotBeRead(t *testing.T) {
	dataDir(t)
	const old, taken = "git@github.com:old/app.git", "git@github.com:new/app.git"
	repo, there := clone(t, old), clone(t, taken)
	addPrivate(t, repo, privateID)
	if err := os.WriteFile(filepath.Join(create(t, there).ProjectBase(), "project.json"), []byte(`{"format":99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	setOrigin(t, repo, old, taken)
	if err := storage.MovePrivate(repo); err == nil {
		t.Error("moved, although the entry there may be this remote's")
	}
}

func TestLeavingSaysWhereTheTasksStay(t *testing.T) {
	dataDir(t)
	repo := clone(t, "")
	addPrivate(t, repo, privateID)
	dir := create(t, repo).ProjectBase()
	setOrigin(t, repo, "", "git@github.com:Acme/app.git")
	stays, err := storage.LeavePrivate(repo)
	if err != nil || stays != dir {
		t.Errorf("%q %v, want %q", stays, err, dir)
	}
	if _, err := os.Stat(filepath.Join(dir, "plan.json")); err != nil {
		t.Error(err)
	}
}

func TestPrivateClaimsReachEveryClone(t *testing.T) {
	dataDir(t)
	if scope := create(t, clone(t, "git@github.com:Acme/app.git")).CoordinationScope(); !scope.Shared || scope.Remotes {
		t.Errorf("%+v", scope)
	}
}

// A clone that was never here finds nothing it can read. It must not take that
// for "no private tasks" when the entry says it is this project's.
func TestAFreshCloneHearsOfALaterFormat(t *testing.T) {
	dataDir(t)
	const url = "git@github.com:Acme/app.git"
	dir := create(t, clone(t, url)).ProjectBase()
	later := `{"format":99,"name":"x","remote":"git@github.com:Acme/app.git","base":".roady","more":1}`
	if err := os.WriteFile(filepath.Join(dir, "project.json"), []byte(later), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.OpenPrivate(clone(t, url)); err == nil {
		t.Error("nothing said")
	}
	if private, err := storage.OpenPrivate(clone(t, "git@github.com:Acme/other.git")); private != nil || err != nil {
		t.Errorf("another project is told: %v %v", private, err)
	}
}

func TestAStoreThatCannotBeReached(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("permissions do not stop this user")
	}
	dir := dataDir(t)
	repo := clone(t, "")
	addPrivate(t, repo, privateID)
	data := filepath.Dir(filepath.Dir(dir))
	if err := os.Chmod(data, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(data, 0o700) }) // #nosec G302 -- a directory
	if _, err := storage.OpenPrivate(repo); err == nil || strings.Contains(err.Error(), "delete") {
		t.Errorf("they are out of reach, not gone: %v", err)
	}
	if private, err := storage.OpenPrivate(clone(t, "")); private != nil || err != nil {
		t.Errorf("a project that has none is told: %v %v", private, err)
	}
}

func TestAProjectInAFolderThatStartsWithTwoDots(t *testing.T) {
	dataDir(t)
	repo := clone(t, "")
	nested := storage.NewFilesystemRepository(filepath.Join(repo.Root(), "..tools"))
	if err := nested.Initialize(); err != nil {
		t.Fatal(err)
	}
	addPrivate(t, nested, privateID)
	if got := sees(t, nested); got != privateID {
		t.Errorf("sees %q", got)
	}
}

// Creating is not finished before the pointer is written. When that fails,
// nobody may have seen the entry yet, or cleaning up would delete their tasks.
func TestAFailedCreationLeavesNothingToUse(t *testing.T) {
	dir := dataDir(t)
	repo := clone(t, "git@github.com:Acme/app.git")
	if err := os.WriteFile(filepath.Join(repo.Root(), ".git", "roady"), nil, 0o600); err != nil { // no folder for the pointer
		t.Fatal(err)
	}
	if _, err := storage.CreatePrivate(repo); err == nil {
		t.Fatal("created without a pointer")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*", "project.json")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	// A creation that was cut off there does not stop the next one.
	if err := os.Mkdir(filepath.Join(dir, "0123456789abcdef"), 0o700); err != nil {
		t.Fatal(err)
	}
	addPrivate(t, clone(t, "git@github.com:Acme/app.git"), privateID)
}

func TestARelativeRemoteIsTheSameInEveryWorktree(t *testing.T) {
	dataDir(t)
	repo := clone(t, "../upstream")
	addPrivate(t, repo, privateID)
	git(t, repo.Root(), "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "x")
	tree := filepath.Join(t.TempDir(), "somewhere", "else")
	git(t, repo.Root(), "worktree", "add", "-q", tree)
	if got := sees(t, storage.NewFilesystemRepository(tree)); got != privateID {
		t.Errorf("sees %q", got)
	}
}

// The pointer stays in the repository's git directory, wherever links in it
// lead.
func TestAPointerIsNotWrittenThroughALink(t *testing.T) {
	dataDir(t)
	outside := t.TempDir()
	victim := filepath.Join(outside, "private")
	if err := os.WriteFile(victim, []byte("0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := clone(t, "")
	shared := filepath.Join(repo.Root(), ".git", "roady")
	if err := errors.Join(os.MkdirAll(shared, 0o700), os.Symlink(outside, filepath.Join(shared, ".roady"))); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.CreatePrivate(repo); err == nil {
		t.Error("created")
	}
	if raw, err := os.ReadFile(victim); err != nil || string(raw) != "0123456789abcdef\n" { // #nosec G304 -- test directory
		t.Errorf("%q %v", raw, err)
	}
}

func TestAnIncompleteEntryIsReported(t *testing.T) {
	for name, content := range map[string]string{"no place": `{"format":1,"name":"app"}`, "a link": ""} {
		dataDir(t)
		repo := clone(t, "")
		addPrivate(t, repo, privateID)
		path := filepath.Join(create(t, repo).ProjectBase(), "project.json")
		var err error
		if content != "" {
			err = os.WriteFile(path, []byte(content), 0o600)
		} else {
			err = errors.Join(os.Rename(path, path+".other"), os.Symlink("project.json.other", path))
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := storage.OpenPrivate(repo); err == nil {
			t.Errorf("%s: opened", name)
		}
		if _, err := storage.CreatePrivate(repo); err == nil {
			t.Errorf("%s: replaced", name)
		}
	}
}

// What is written must be readable again, or the tasks are lost, and an entry
// nobody can read stops other projects too.
func TestAnEntryThatCouldNotBeReadAgainIsNotWritten(t *testing.T) {
	dir := dataDir(t)
	long := clone(t, "") // the address does not fit on a command line everywhere
	config, err := os.OpenFile(filepath.Join(long.Root(), ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = config.WriteString("[remote \"origin\"]\n\turl = https://example.com/" + strings.Repeat("a", 70<<10) + "\n")
	if err := errors.Join(err, config.Close()); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.CreatePrivate(long); err == nil {
		t.Error("created for an address that is too long")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*", "project.json")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	addPrivate(t, clone(t, "git@github.com:Acme/app.git"), privateID)
}

func TestNoFolderIsMadeThroughALink(t *testing.T) {
	dataDir(t)
	outside := t.TempDir()
	repo := clone(t, "")
	if err := os.Symlink(outside, filepath.Join(repo.Root(), ".git", "roady")); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.CreatePrivate(repo); err == nil {
		t.Error("created")
	}
	if made, _ := os.ReadDir(outside); len(made) > 0 {
		t.Errorf("made %v", made)
	}
}

// Another data directory, or a store that was deleted, is not "no private
// tasks" for a repository that had some.
func TestAStoreThatIsGoneIsReported(t *testing.T) {
	const url = "git@github.com:Acme/app.git"
	for name, lose := range map[string]func(dir string) error{
		"all of it": os.RemoveAll,
		"a file instead": func(dir string) error {
			return errors.Join(os.RemoveAll(dir), os.WriteFile(dir, nil, 0o600))
		},
		"a link instead": func(dir string) error {
			entries, _ := filepath.Glob(filepath.Join(dir, "????????????????"))
			if len(entries) != 1 {
				return fmt.Errorf("entries: %v", entries)
			}
			return errors.Join(os.Rename(entries[0], dir+".moved"), os.Symlink(dir+".moved", entries[0]))
		},
		"an empty entry instead": func(dir string) error {
			files, _ := filepath.Glob(filepath.Join(dir, "????????????????", "*"))
			if len(files) == 0 {
				return errors.New("nothing to lose")
			}
			for _, file := range files {
				if err := os.RemoveAll(file); err != nil {
					return err
				}
			}
			return nil
		},
		"this entry": func(dir string) error {
			return errors.Join(os.RemoveAll(dir), os.Mkdir(dir, 0o700))
		},
	} {
		dir := dataDir(t)
		repo := clone(t, url)
		addPrivate(t, repo, privateID)
		if err := lose(dir); err != nil {
			t.Fatal(err)
		}
		pointer := pointerOf(repo, ".roady")
		if _, err := storage.OpenPrivate(repo); err == nil || !strings.Contains(err.Error(), pointer) {
			t.Errorf("%s: opened: %v", name, err)
		}
		if _, err := storage.CreatePrivate(repo); err == nil {
			t.Errorf("%s: replaced", name)
		}
		if private, err := storage.OpenPrivate(clone(t, url)); private != nil || err != nil {
			t.Errorf("%s: a clone that never had any is told: %v %v", name, private, err)
		}
		// The way out the message names.
		if err := os.Remove(pointer); err != nil {
			t.Fatal(err)
		}
		if private, err := storage.OpenPrivate(repo); private != nil || err != nil {
			t.Errorf("%s: still told: %v %v", name, private, err)
		}
	}
}

func TestALostStoreIsSaidThoughAnotherCloneHasANewOne(t *testing.T) {
	const url = "git@github.com:Acme/app.git"
	dir := dataDir(t)
	repo := clone(t, url)
	addPrivate(t, repo, privateID)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	addPrivate(t, clone(t, url), "private-0badcafe")
	if _, err := storage.OpenPrivate(repo); err == nil {
		t.Error("nothing said")
	}
	if err := os.Remove(pointerOf(repo, ".roady")); err != nil {
		t.Fatal(err)
	}
	if got := sees(t, repo); got != "private-0badcafe" {
		t.Errorf("sees %q", got)
	}
}

// Taken for the same by mistake, one project would see the private tasks of
// another, so nothing is read into an address.
func TestAnAddressCountsExactlyAsItIsWritten(t *testing.T) {
	dataDir(t)
	for i, url := range []string{
		"git@github.com:Acme/app.git", "git@github.com:Acme/app", "git@github.com:acme/app.git", "git@github.com:/Acme/app.git",
		"https://github.com/Acme/app.git", "https://github.com:443/Acme/app.git", "https://github.com/Acme%2Fapp.git",
		"ssh://git@github.com/Acme/app.git", "ssh://git@github.com:22/Acme/app.git",
		"anna@host:app", "ben@host:app", "anna@host:app ", "host:app",
		"file:///srv/app", "/srv/app", "file://server/srv/app",
	} {
		if got := sees(t, clone(t, url)); got != "" {
			t.Errorf("%q sees %q", url, got)
		}
		id := fmt.Sprintf("private-%08x", i)
		addPrivate(t, clone(t, url), id)
		if got := sees(t, clone(t, url)); got != id {
			t.Errorf("%q sees %q, want %q", url, got, id)
		}
	}
}

// The same words name another repository from every place.
func TestARelativeRemoteIsNotSharedBetweenRepositories(t *testing.T) {
	for _, url := range []string{"../upstream", "upstream", "./a:b"} {
		dataDir(t)
		repo := clone(t, url)
		addPrivate(t, repo, privateID)
		if got := sees(t, repo); got != privateID {
			t.Errorf("%s: the repository itself sees %q", url, got)
		}
		if got := sees(t, clone(t, url)); got != "" {
			t.Errorf("%s: another one sees %q", url, got)
		}
	}
}

func TestAnAddressWithASecretIsRefused(t *testing.T) {
	const secret = "s3cret"
	for _, url := range []string{
		"https://" + secret + "@example.com/app", "https://anna:" + secret + "@example.com/app",
		"https://anna:" + secret + "/x@example.com/app", "https://anna:12/" + secret + "@example.com/app",
		"https://example.com/app.git?token=" + secret, "https://example.com/app.git#" + secret, "https://example.com?token=" + secret,
		"ssh://anna:" + secret + "@example.com/app", "ssh://anna:12/" + secret + "@example.com/app", "ssh://anna@b:" + secret + "@example.com/app",
		"file://server/app.git?token=" + secret, "file://anna:" + secret + "@server/app.git",
		"anna:" + secret + "@example.com:app", "https://example.com/" + secret + "\nb",
	} {
		dir := dataDir(t)
		repo := clone(t, url)
		_, err := storage.CreatePrivate(repo)
		if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "\n") {
			t.Errorf("%q: %v", url, err)
		}
		if stored, _ := filepath.Glob(filepath.Join(dir, "*", "project.json")); len(stored) > 0 {
			t.Errorf("%q: stored", url)
		}
		if private, err := storage.OpenPrivate(repo); private != nil || err != nil {
			t.Errorf("%q: public work is disturbed: %v %v", url, private, err)
		}
	}
}

// The name of a remote is any text in the config, so no message repeats it.
func TestTheNameOfARemoteIsNotRepeated(t *testing.T) {
	for _, url := range []string{"https://anna:x@example.com/app", "https://example.com/" + strings.Repeat("a", 5000), "several"} {
		dataDir(t)
		repo := clone(t, "")
		config := fmt.Sprintf("[remote \"s3cret\x1b[2J\"]\n\turl = %s\n", url)
		if url == "several" {
			config += "[remote \"work\"]\n\turl = https://example.com/app\n"
		}
		path := filepath.Join(repo.Root(), ".git", "config")
		raw, err := os.ReadFile(path) // #nosec G304 -- the test's own repository
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(raw, config...), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := storage.CreatePrivate(repo); err == nil || strings.ContainsAny(err.Error(), "\x1b") || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%.40s: %v", url, err)
		}
	}
}

// Whoever keeps their home directory in git does not publish the store, and
// keeps the rules they add there.
func TestGitDoesNotTakeTheStore(t *testing.T) {
	path := filepath.Join(dataDir(t), ".gitignore")
	addPrivate(t, clone(t, ""), privateID)
	for _, c := range []struct{ before, want string }{
		{"*\n", "*\n"}, {"# mine\n*\n", "# mine\n*\n"}, {"", "*\n"}, {"*.log", "*.log\n*\n"},
	} {
		if err := os.WriteFile(path, []byte(c.before), 0o600); err != nil {
			t.Fatal(err)
		}
		addPrivate(t, clone(t, ""), privateID)
		if raw, err := os.ReadFile(path); string(raw) != c.want { // #nosec G304 -- the test's own file
			t.Errorf("%q becomes %q %v, want %q", c.before, raw, err, c.want)
		}
	}
}
