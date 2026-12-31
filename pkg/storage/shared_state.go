package storage

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

// Execution state is shared by every worktree of a git repository: it lives
// in the common git directory, so a claim or a completion in one worktree is
// seen by the others at once (docs/rfcs/0002-shared-execution-state.md). The
// checkout's .roady/state.json is kept as a mirror for commits and review.

// SharedStateDir is the directory under the common git dir that holds it.
const SharedStateDir = "roady"

// gitCommonDir finds the common git directory for dir without running git:
// the nearest .git above it is either that directory, or a file naming the
// worktree's git dir, whose commondir file points at the common one. It also
// returns the worktree's top-level directory.
func gitCommonDir(dir string) (common, top string, ok bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", "", false
	}
	for d := abs; ; d = filepath.Dir(d) {
		dotgit := filepath.Join(d, ".git")
		info, err := os.Stat(dotgit)
		if err == nil {
			if info.IsDir() {
				return canonical(dotgit), d, true
			}
			gitdir, ok := readGitdirFile(dotgit)
			if !ok {
				return "", "", false
			}
			raw, err := os.ReadFile(filepath.Join(gitdir, "commondir")) // #nosec G304 -- inside the repository's git dir
			if err != nil {
				return canonical(gitdir), d, true // a plain linked git dir without commondir is its own common dir
			}
			c := strings.TrimSpace(string(raw))
			if !filepath.IsAbs(c) {
				c = filepath.Join(gitdir, c)
			}
			return canonical(c), d, true
		}
		if parent := filepath.Dir(d); parent == d {
			return "", "", false
		}
	}
}

// canonical resolves symlinks so every worktree names the common dir the same
// way: the main checkout reaches it through the path it was opened at, a linked
// worktree through the path git wrote into its .git file, and the two differ
// whenever a symlink is involved (/var and /private/var on macOS).
func canonical(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

// readGitdirFile reads a ".git" file ("gitdir: <path>").
func readGitdirFile(path string) (string, bool) {
	raw, err := os.ReadFile(path) // #nosec G304 -- the repository's own .git file
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(raw))
	gitdir, found := strings.CutPrefix(line, "gitdir:")
	if !found {
		return "", false
	}
	gitdir = strings.TrimSpace(gitdir)
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(filepath.Dir(path), gitdir)
	}
	return filepath.Clean(gitdir), true
}

// sharedStatePath returns where this project's shared state lives, or ""
// when state stays in the checkout: outside git, or turned off by policy.
func (r *FilesystemRepository) sharedStatePath() string {
	if r.IsPrivate() {
		return "" // already in one place for every clone
	}
	if cfg, err := r.LoadPolicy(); err == nil && cfg != nil && cfg.SharedState != nil && !*cfg.SharedState {
		return ""
	}
	return r.sharedStateFile()
}

func (r *FilesystemRepository) sharedStateFile() string {
	common, top, ok := gitCommonDir(r.root)
	if !ok {
		return ""
	}
	base, err := filepath.Abs(r.ProjectBase())
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(top, base)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.Join(common, SharedStateDir, rel, StateFile)
}

// SharesStateWithWorktrees reports whether the shared state is read by another
// worktree as well. One that was deleted and not yet pruned by git counts.
func (r *FilesystemRepository) SharesStateWithWorktrees() bool {
	if r.sharedStatePath() == "" {
		return false
	}
	common, _, _ := gitCommonDir(r.root)
	entries, err := os.ReadDir(filepath.Join(common, "worktrees"))
	return err == nil && len(entries) > 0
}

// StateLocation reports where execution state is read from and written to:
// the shared file in the common git dir, or the checkout's state.json.
func (r *FilesystemRepository) StateLocation() (path string, shared bool) {
	if p := r.sharedStatePath(); p != "" {
		return p, true
	}
	p, _ := r.ResolvePath(StateFile)
	return p, false
}

// CoordinationScope reports how far this project's claims reach: shared by
// the repository's worktrees, or kept in this checkout, and whether the
// repository has remotes (so clones that do not share them may exist).
func (r *FilesystemRepository) CoordinationScope() planning.CoordinationScope {
	if r.IsPrivate() {
		return planning.CoordinationScope{Shared: true} // every clone on this machine
	}
	if r.sharedStatePath() == "" {
		return planning.CoordinationScope{}
	}
	common, _, _ := gitCommonDir(r.root)
	cfg, err := os.ReadFile(filepath.Join(common, "config")) // #nosec G304 -- the repository's own git config
	return planning.CoordinationScope{Shared: true, Remotes: err == nil && strings.Contains(string(cfg), "[remote \"")}
}
