// Package github reads issues from GitHub: through gh when it is installed,
// otherwise over HTTPS with a token from the environment. It only reads, and it
// stores nothing.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/application"
)

// MaxIssues is how many open issues one import reads at most.
const MaxIssues = 2000

const (
	pageSize = 100
	maxPage  = 32 << 20 // bytes
	timeout  = 2 * time.Minute
)

// apiURL is replaced by tests.
var apiURL = "https://api.github.com"

var repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

// CheckRepo refuses what is not OWNER/REPO.
func CheckRepo(repo string) error {
	if !repoName.MatchString(repo) || strings.HasSuffix(repo, "/.") || strings.HasSuffix(repo, "/..") {
		return fmt.Errorf("%q is not a repository on GitHub: name it as OWNER/REPO", repo)
	}
	return nil
}

var remoteName = regexp.MustCompile(`^(?:(?:https://(?:[^/@?#]+@)?|ssh://git@)github\.com/|git@github\.com:)([^/]+/[^/]+?)(?:\.git)?/?$`)

// RepoOfRemote is OWNER/REPO of a remote address on github.com, or "".
func RepoOfRemote(address string) string {
	m := remoteName.FindStringSubmatch(strings.TrimSpace(address))
	if m == nil || CheckRepo(m[1]) != nil {
		return ""
	}
	return m[1]
}

// OpenIssues reads the open issues of a repository.
func OpenIssues(ctx context.Context, repo string) ([]application.Issue, error) {
	if err := CheckRepo(repo); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if gh, err := exec.LookPath("gh"); err == nil {
		return withGH(ctx, gh, repo)
	}
	return withHTTP(ctx, repo, token())
}

// host is named in every call of gh, which else asks the server in GH_HOST.
const host = "github.com"

// Visibility is who can read a repository.
type Visibility string

const (
	Public   Visibility = "public"
	Private  Visibility = "private"
	Internal Visibility = "internal" // to an organisation
	// Unknown is every other answer, and none. It never counts as public.
	Unknown Visibility = "unknown"
)

// VisibilityOf asks GitHub who can read a repository.
func VisibilityOf(ctx context.Context, repo string) Visibility {
	if CheckRepo(repo) != nil {
		return Unknown
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var answer struct {
		Visibility string `json:"visibility"`
	}
	if gh, err := exec.LookPath("gh"); err == nil {
		// #nosec G204 -- repo has the form OWNER/REPO, and no shell is involved
		raw, err := exec.CommandContext(ctx, gh, "repo", "view", host+"/"+repo, "--json", "visibility").Output()
		if err != nil || json.Unmarshal(raw, &answer) != nil {
			return Unknown
		}
	} else if get(ctx, apiURL+"/repos/"+repo, token(), &answer) != nil {
		return Unknown
	}
	switch v := Visibility(strings.ToLower(answer.Visibility)); v {
	case Public, Private, Internal:
		return v
	}
	return Unknown
}

func token() string {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if t := strings.TrimSpace(os.Getenv(name)); t != "" {
			return t
		}
	}
	return ""
}

type ghLabel struct {
	Name string `json:"name"`
}

func names(labels []ghLabel) []string {
	var out []string
	for _, l := range labels {
		out = append(out, l.Name)
	}
	return out
}

func withGH(ctx context.Context, gh, repo string) ([]application.Issue, error) {
	// #nosec G204 -- repo has the form OWNER/REPO, and no shell is involved
	cmd := exec.CommandContext(ctx, gh, "issue", "list", "--repo", host+"/"+repo, "--state", "open",
		"--limit", strconv.Itoa(MaxIssues+1), "--json", "number,title,body,labels,url")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("gh could not read the issues of %s: %s", repo, firstLine(stderr.String(), err))
	}
	var list []struct {
		Number int       `json:"number"`
		Title  string    `json:"title"`
		Body   string    `json:"body"`
		URL    string    `json:"url"`
		Labels []ghLabel `json:"labels"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("read the answer of gh: %w", err)
	}
	var out []application.Issue
	for _, i := range list {
		out = append(out, application.Issue{Number: i.Number, Title: i.Title, Body: i.Body, URL: i.URL, Labels: names(i.Labels)})
	}
	return limited(out, repo)
}

func firstLine(text string, err error) string {
	if line, _, _ := strings.Cut(strings.TrimSpace(application.PlainText(text)), "\n"); line != "" {
		return line
	}
	return err.Error()
}

func withHTTP(ctx context.Context, repo, token string) ([]application.Issue, error) {
	var out []application.Issue
	for page := 1; len(out) <= MaxIssues; page++ {
		var list []struct {
			Number      int             `json:"number"`
			Title       string          `json:"title"`
			Body        string          `json:"body"`
			URL         string          `json:"html_url"`
			Labels      []ghLabel       `json:"labels"`
			PullRequest json.RawMessage `json:"pull_request"`
		}
		if err := get(ctx, fmt.Sprintf("%s/repos/%s/issues?state=open&per_page=%d&page=%d", apiURL, repo, pageSize, page), token, &list); err != nil {
			return nil, fmt.Errorf("read the issues of %s: %w", repo, err)
		}
		for _, i := range list {
			if len(i.PullRequest) == 0 { // the API lists pull requests as issues
				out = append(out, application.Issue{Number: i.Number, Title: i.Title, Body: i.Body, URL: i.URL, Labels: names(i.Labels)})
			}
		}
		if len(list) < pageSize {
			break
		}
	}
	return limited(out, repo)
}

func get(ctx context.Context, url, token string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "roady")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		hint := ""
		if token == "" {
			hint = "; install gh, or set GH_TOKEN"
		}
		return fmt.Errorf("GitHub answered %s%s", res.Status, hint)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxPage+1))
	if err == nil && len(raw) > maxPage {
		err = errors.New("the answer is too large")
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// limited refuses a list that was cut off: a part would look like the whole.
func limited(issues []application.Issue, repo string) ([]application.Issue, error) {
	if len(issues) > MaxIssues {
		return nil, fmt.Errorf("%s has more than %d open issues, more than one import reads", repo, MaxIssues)
	}
	return issues, nil
}
