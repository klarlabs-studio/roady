package storage

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// projectRemote is the address of the remote a clone has, exactly as git has
// it, or "" without one. The remote origin counts, or the only one there is.
// Two ways to write one address are two addresses: taken for the same by
// mistake, one project would see the private tasks of another.
func projectRemote(common string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// #nosec G204 -- fixed command, the path is the repository's own git dir
	out, err := exec.CommandContext(ctx, "git", "--git-dir="+common, "config", "--local", "-z", "--get-regexp", `^remote\..*\.url$`).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil // no remote
	}
	if err != nil {
		return "", fmt.Errorf("read the remotes of the repository: %w", err)
	}
	urls := map[string]string{}
	for entry := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		key, value, _ := strings.Cut(entry, "\n")
		name := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url")
		if _, seen := urls[name]; !seen {
			urls[name] = value
		}
	}
	// No error repeats a name: it is any text, as an address is.
	address, ok := urls["origin"]
	if !ok {
		if len(urls) > 1 {
			return "", errors.New("which remote is this project's? There are several, and none is called origin; `git remote rename <name> origin` says so")
		}
		for _, address = range urls { // the only one
		}
	}
	switch {
	case localAndRelative(address):
		return "", nil // it says which repository only from here
	case !keepable(address):
		return "", errors.New("the address of this repository's remote may hold a password or a token, and private tasks would keep it: use `git remote set-url` with an address without one")
	case len(address) > 4096 || !utf8.ValidString(address) || strings.ContainsFunc(address, unicode.IsControl):
		return "", errors.New("the address of this repository's remote cannot be read")
	}
	return address, nil
}

// localAndRelative reports whether git takes the address for a path that
// starts at the clone.
func localAndRelative(address string) bool {
	host, _, colon := strings.Cut(address, ":")
	return !filepath.IsAbs(address) && (!colon || strings.Contains(host, "/"))
}

// keepable reports whether an address can be stored and shown. One that may
// hold a secret cannot: with https even the user alone can be a token.
func keepable(address string) bool {
	if filepath.IsAbs(address) {
		return true
	}
	scheme, rest, isURL := strings.Cut(address, "://")
	if !isURL {
		scheme, rest = "", address
	} else if strings.ContainsAny(rest, "?#") {
		return false
	}
	user, rest, hasUser := strings.Cut(rest, "@")
	if !hasUser {
		return true
	}
	ssh := !isURL || strings.Contains(strings.ToLower(scheme), "ssh")
	return ssh && !strings.ContainsAny(user, ":/") && !strings.Contains(rest, "@")
}
