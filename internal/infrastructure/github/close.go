package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/felixgeelhaar/roady/pkg/application"
)

// Tracker reads and closes issues on github.com.
type Tracker struct{}

var issueLink = regexp.MustCompile(`^https://github\.com/([^/]+/[^/]+)/issues/([1-9][0-9]*)$`)

// issuePath is the address of an issue in the API. The link is the only thing
// that says which repository is meant.
func issuePath(link string) (string, error) {
	m := issueLink.FindStringSubmatch(link)
	if m == nil || CheckRepo(m[1]) != nil {
		return "", fmt.Errorf("%q is not the link of an issue on GitHub", application.PlainText(link))
	}
	return "/repos/" + m[1] + "/issues/" + m[2], nil
}

const maxEventPages = 10

// Look reads the state of an issue, and with a time whether somebody has
// commented on it or opened it again since.
func (Tracker) Look(ctx context.Context, link string, since time.Time) (application.IssueNow, error) {
	var now application.IssueNow
	path, err := issuePath(link)
	if err != nil {
		return now, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var issue struct {
		State string `json:"state"`
		URL   string `json:"html_url"`
	}
	if err := call(ctx, http.MethodGet, path, nil, &issue); err != nil {
		return now, err
	}
	switch issue.State {
	case "closed":
		return now, nil
	case "open":
		now.Open = true
	default:
		return now, errors.New("GitHub does not say whether it is open")
	}
	if !strings.EqualFold(issue.URL, link) {
		now.Stays = "the issue has moved to " + application.PlainText(issue.URL)
		return now, nil
	}
	if since.IsZero() {
		return now, nil
	}
	var comments []struct{}
	at := since.UTC().Format(time.RFC3339)
	if err := call(ctx, http.MethodGet, path+"/comments?per_page=1&since="+url.QueryEscape(at), nil, &comments); err != nil {
		return now, err
	}
	if len(comments) > 0 {
		now.Stays = "somebody commented after the task was finished"
		return now, nil
	}
	for page := 1; page <= maxEventPages; page++ {
		var events []struct {
			Event string    `json:"event"`
			At    time.Time `json:"created_at"`
		}
		if err := call(ctx, http.MethodGet, fmt.Sprintf("%s/events?per_page=%d&page=%d", path, pageSize, page), nil, &events); err != nil {
			return now, err
		}
		for _, e := range events {
			if e.Event == "reopened" && !e.At.Before(since.Truncate(time.Second)) {
				now.Stays = "somebody opened the issue again after the task was finished"
				return now, nil
			}
		}
		if len(events) < pageSize {
			return now, nil
		}
	}
	return now, errors.New("the issue has too long a history to look through")
}

// Close closes the issue first. The other way round a failure would leave a
// comment, and the next run would take that for somebody's answer.
func (Tracker) Close(ctx context.Context, link, comment string) (bool, error) {
	path, err := issuePath(link)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var issue struct {
		State string `json:"state"`
	}
	if err := call(ctx, http.MethodPatch, path, map[string]string{"state": "closed", "state_reason": "completed"}, &issue); err != nil {
		return false, err
	}
	if issue.State != "closed" {
		return false, errors.New("GitHub did not close it")
	}
	var made struct{}
	return true, call(ctx, http.MethodPost, path+"/comments", map[string]string{"body": comment}, &made)
}

// call asks the API through gh, or over HTTPS with a token of the environment.
func call(ctx context.Context, method, path string, body, into any) error {
	var sent []byte
	if body != nil {
		var err error
		if sent, err = json.Marshal(body); err != nil {
			return err
		}
	}
	gh, err := exec.LookPath("gh")
	if err != nil {
		return send(ctx, method, apiURL+path, token(), sent, into)
	}
	args := []string{"api", "--hostname", host, "--method", method, strings.TrimPrefix(path, "/")}
	if sent != nil {
		args = append(args, "--input", "-")
	}
	cmd := exec.CommandContext(ctx, gh, args...) // #nosec G204 -- the path is made of a checked OWNER/REPO and a number, and no shell is involved
	cmd.Stdin = bytes.NewReader(sent)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("gh: %s", firstLine(stderr.String(), err))
	}
	return json.Unmarshal(raw, into)
}

func send(ctx context.Context, method, address, token string, body []byte, into any) error {
	if method != http.MethodGet && token == "" {
		return errors.New("closing needs gh, or GH_TOKEN")
	}
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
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
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		return fmt.Errorf("GitHub answered %s", res.Status)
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
