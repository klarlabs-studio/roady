package github

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const link = "https://github.com/a/b/issues/7"

// hub answers for GitHub and keeps what it was asked.
func hub(t *testing.T, answers map[string]string) *[]string {
	t.Helper()
	asked := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		call := r.Method + " " + r.URL.String()
		*asked = append(*asked, strings.TrimSpace(call+" "+string(body)))
		answer, ok := answers[r.Method+" "+r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
		_, _ = fmt.Fprint(w, answer)
	}))
	t.Cleanup(srv.Close)
	old := apiURL
	t.Cleanup(func() { apiURL = old })
	apiURL = srv.URL
	t.Setenv("PATH", t.TempDir()) // no gh
	t.Setenv("GH_TOKEN", "from-env")
	return asked
}

func TestLookAtAnIssue(t *testing.T) {
	const path = "GET /repos/a/b/issues/7"
	open := `{"state":"open","html_url":"https://github.com/A/b/issues/7"}`
	since := time.Date(2026, 12, 1, 12, 0, 0, 500, time.UTC)
	for name, tc := range map[string]struct {
		answers map[string]string
		open    bool
		stays   string
		fails   bool
	}{
		"nothing since":         {map[string]string{path: open, path + "/comments": `[]`, path + "/events": `[{"event":"reopened","created_at":"2026-11-30T00:00:00Z"},{"event":"labeled","created_at":"2026-12-02T00:00:00Z"}]`}, true, "", false},
		"a comment":             {map[string]string{path: open, path + "/comments": `[{"id":1}]`}, true, "commented", false},
		"opened again":          {map[string]string{path: open, path + "/comments": `[]`, path + "/events": `[{"event":"reopened","created_at":"2026-12-01T12:00:00Z"}]`}, true, "opened the issue again", false},
		"closed":                {map[string]string{path: `{"state":"closed"}`}, false, "", false},
		"moved":                 {map[string]string{path: `{"state":"open","html_url":"https://github.com/other/b/issues/9"}`}, true, "moved to https://github.com/other/b/issues/9", false},
		"no word on the state":  {map[string]string{path: `{}`}, false, "", true},
		"gone":                  {map[string]string{}, false, "", true},
		"comments not readable": {map[string]string{path: open}, true, "", true},
		"events not readable":   {map[string]string{path: open, path + "/comments": `[]`}, true, "", true},
	} {
		t.Run(name, func(t *testing.T) {
			asked := hub(t, tc.answers)
			now, err := Tracker{}.Look(t.Context(), link, since)
			if now.Open != tc.open || !strings.Contains(now.Stays, tc.stays) || (tc.stays == "") != (now.Stays == "") || (err != nil) != tc.fails {
				t.Errorf("%+v %v", now, err)
			}
			for _, call := range *asked {
				if !strings.HasPrefix(call, "GET ") {
					t.Errorf("looking wrote: %s", call)
				}
			}
			if name == "nothing since" && !slices.Contains(*asked, "GET /repos/a/b/issues/7/comments?per_page=1&since=2026-12-01T12%3A00%3A00Z") {
				t.Errorf("%q", *asked)
			}
		})
	}
}

func TestCloseAnIssue(t *testing.T) {
	const patch, post = "PATCH /repos/a/b/issues/7", "POST /repos/a/b/issues/7/comments"
	asked := hub(t, map[string]string{patch: `{"state":"closed"}`, post: `{}`})
	if closed, err := (Tracker{}).Close(t.Context(), link, "Done."); err != nil || !closed {
		t.Errorf("%v %v", closed, err)
	}
	if want := []string{patch + ` {"state":"closed","state_reason":"completed"}`, post + ` {"body":"Done."}`}; !slices.Equal(*asked, want) {
		t.Errorf("%q", *asked)
	}
	hub(t, map[string]string{patch: `{"state":"closed"}`})
	if closed, err := (Tracker{}).Close(t.Context(), link, "Done."); err == nil || !closed {
		t.Errorf("the comment is missing: %v %v", closed, err)
	}
	asked = hub(t, map[string]string{patch: `{"state":"open"}`, post: `{}`})
	if closed, err := (Tracker{}).Close(t.Context(), link, "Done."); err == nil || closed || len(*asked) != 1 {
		t.Errorf("%v %v %q", closed, err, *asked)
	}
	asked = hub(t, map[string]string{patch: `{"state":"closed"}`, post: `{}`})
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	if closed, err := (Tracker{}).Close(t.Context(), link, "Done."); err == nil || closed || len(*asked) != 0 {
		t.Errorf("without a token: %v %v %q", closed, err, *asked)
	}
}

func TestOnlyALinkOfGitHubIsAnIssue(t *testing.T) {
	asked := hub(t, nil)
	for _, bad := range []string{"", "https://example.com/a/b/issues/7", "https://github.com/a/b/pull/7", "https://github.com/a/b/issues/0", "https://github.com/a/../issues/7",
		"https://github.com/a/b/issues/7/comments", "https://github.com/a/b/issues/7?x=1", "http://github.com/a/b/issues/7"} {
		if _, err := (Tracker{}).Look(t.Context(), bad, time.Time{}); err == nil {
			t.Errorf("looked at %q", bad)
		}
		if closed, err := (Tracker{}).Close(t.Context(), bad, "Done."); err == nil || closed {
			t.Errorf("closed %q", bad)
		}
	}
	if len(*asked) != 0 {
		t.Errorf("%q", *asked)
	}
}

func TestIssuesThroughTheAPIOfGH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for gh is a shell script")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\necho \"$@\" >> '" + dir + "/calls'\ncat >> '" + dir + "/calls'\necho '{\"state\":\"closed\"}'\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700); err != nil { // #nosec G306 -- it has to run
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if closed, err := (Tracker{}).Close(t.Context(), link, "Done."); err != nil || !closed {
		t.Fatalf("%v %v", closed, err)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls")) // #nosec G304 -- the test's own file
	want := "api --hostname github.com --method PATCH repos/a/b/issues/7 --input -\n" + `{"state":"closed","state_reason":"completed"}` +
		"api --hostname github.com --method POST repos/a/b/issues/7/comments --input -\n" + `{"body":"Done."}`
	if string(calls) != want {
		t.Errorf("%s", calls)
	}
}
