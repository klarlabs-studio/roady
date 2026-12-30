package storage

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// RoadyRevision reports the checkout's HEAD and whether .roady has changes.
// A checkout without a commit has a nil head. Outside git both values are nil.
func (r *FilesystemRepository) RoadyRevision(ctx context.Context) (head *string, dirty *bool, err error) {
	_, top, ok := gitCommonDir(r.root)
	if !ok {
		return nil, nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	git := func(args ...string) ([]byte, error) {
		base := []string{"-C", top, "--no-optional-locks", "-c", "core.fsmonitor=false"}
		cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
		cmd.Env = append(cmd.Environ(), "GIT_NO_LAZY_FETCH=1")
		return cmd.Output()
	}
	out, err := git("rev-parse", "--short=7", "--verify", "--quiet", "HEAD")
	var exit *exec.ExitError
	switch {
	case err == nil:
		value := strings.TrimSpace(string(out))
		head = &value
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		// An unborn branch can still have uncommitted changes.
	default:
		return nil, nil, fmt.Errorf("read HEAD: %w", err)
	}

	out, err = git("status", "--porcelain=v1", "--untracked-files=all", "--ignore-submodules=dirty", "--", RoadyDir)
	if err != nil {
		return nil, nil, fmt.Errorf("read .roady changes: %w", err)
	}
	changed := len(out) > 0
	return head, &changed, nil
}
