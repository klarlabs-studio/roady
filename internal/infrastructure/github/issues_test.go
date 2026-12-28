package github

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode"
)

func TestRepoNames(t *testing.T) {
	for address, want := range map[string]string{
		"git@github.com:acme/app.git": "acme/app", "https://github.com/acme/app": "acme/app", "https://github.com/acme/app.git\n": "acme/app",
		"ssh://git@github.com/acme/my.app.git": "acme/my.app", "https://user:secret@github.com/acme/app.git": "acme/app",
		"https://example.com/github.com/acme/app": "", "git@example.com:acme/app.git": "", "https://github.com.example.com/a/b": "", "https://example.com?@github.com/a/b": "", "https://example.com#@github.com/a/b": "", "git@github.com/acme/app.git": "", "https://github.com:acme/app": "", "../app": "", "": "",
	} {
		if got := RepoOfRemote(address); got != want {
			t.Errorf("%q: %q, want %q", address, got, want)
		}
	}
	for _, bad := range []string{"", "app", "-R/app", "--web", "a/b/c", "a/..", "a/b?x=1", "a b/c", "a/b\n"} {
		if CheckRepo(bad) == nil {
			t.Errorf("%q went through", bad)
		}
		if _, err := OpenIssues(t.Context(), bad); err == nil {
			t.Errorf("%q was read", bad)
		}
	}
}

func TestIssuesOverHTTP(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.String()+" "+r.Header.Get("Authorization"))
		if r.URL.Query().Get("page") == "2" {
			_, _ = fmt.Fprint(w, `[{"number":101,"title":"Last","body":null,"html_url":"https://github.com/a/b/issues/101","labels":[{"name":"bug"}]}]`)
			return
		}
		var items []string
		for n := 1; n <= pageSize; n++ {
			extra := ""
			if n%2 == 0 {
				extra = `,"pull_request":{"url":"x"}`
			}
			items = append(items, fmt.Sprintf(`{"number":%d,"title":"T","body":"B","html_url":"https://github.com/a/b/issues/%d"%s}`, n, n, extra))
		}
		_, _ = fmt.Fprint(w, "["+strings.Join(items, ",")+"]")
	}))
	defer srv.Close()
	defer func(old string) { apiURL = old }(apiURL)
	apiURL = srv.URL
	t.Setenv("PATH", t.TempDir()) // no gh
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "from-env")

	got, err := OpenIssues(t.Context(), "a/b")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != pageSize/2+1 || got[len(got)-1].Title != "Last" || got[len(got)-1].Labels[0] != "bug" {
		t.Errorf("%d issues, last %+v", len(got), got[len(got)-1])
	}
	if len(asked) != 2 || !strings.Contains(asked[0], "/repos/a/b/issues?state=open") || !strings.HasSuffix(asked[0], "Bearer from-env") {
		t.Errorf("%v", asked)
	}
}

func TestARefusalSaysWhatHelps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	defer srv.Close()
	defer func(old string) { apiURL = old }(apiURL)
	apiURL = srv.URL
	if _, err := withHTTP(t.Context(), "a/b", ""); err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "GH_TOKEN") {
		t.Error(err)
	}
	if _, err := withHTTP(t.Context(), "a/b", "secret-token"); err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Error(err)
	}
}

func TestVisibility(t *testing.T) {
	for answer, want := range map[string]Visibility{
		`{"visibility":"public"}`: Public, `{"visibility":"PRIVATE"}`: Private, `{"visibility":"internal"}`: Internal,
		`{"visibility":"new"}`: Unknown, `{"private":false}`: Unknown, `{}`: Unknown, `no JSON`: Unknown, "": Unknown,
	} {
		t.Run(answer, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/repos/a/b" || answer == "" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = fmt.Fprint(w, answer)
			}))
			defer srv.Close()
			defer func(old string) { apiURL = old }(apiURL)
			apiURL = srv.URL
			t.Setenv("PATH", t.TempDir()) // no gh
			if got := VisibilityOf(t.Context(), "a/b"); got != want {
				t.Errorf("%s, want %s", got, want)
			}
		})
	}
	if got := VisibilityOf(t.Context(), "--web"); got != Unknown {
		t.Errorf("%s", got)
	}
}

func TestVisibilityThroughGH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for gh is a shell script")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for script, want := range map[string]Visibility{`[ "$3" = github.com/a/b ] && echo '{"visibility":"PUBLIC"}'`: Public, `echo '{"visibility":"PRIVATE"}'`: Private, "exit 1": Unknown} {
		if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { // #nosec G306 -- it has to run
			t.Fatal(err)
		}
		if got := VisibilityOf(t.Context(), "a/b"); got != want {
			t.Errorf("%s: %s, want %s", script, got, want)
		}
	}
}

func TestIssuesThroughGH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for gh is a shell script")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\necho \"$@\" > \"$(dirname \"$0\")/args\"\n" +
		`echo '[{"number":5,"title":"T","body":"B","url":"https://github.com/a/b/issues/5","labels":[{"name":"P1"}]}]'` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700); err != nil { // #nosec G306 -- it has to run
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	got, err := OpenIssues(t.Context(), "a/b")
	if err != nil || len(got) != 1 || got[0].Number != 5 || got[0].Labels[0] != "P1" {
		t.Fatalf("%+v %v", got, err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args")) // #nosec G304 -- the test's own file
	if !strings.HasPrefix(string(args), "issue list --repo github.com/a/b --state open") {
		t.Errorf("%s", args)
	}
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\nprintf 'not \\033[31mlogged in\\a\\n' >&2\nexit 4\n"), 0o700); err != nil { // #nosec G306 -- it has to run
		t.Fatal(err)
	}
	if _, err := OpenIssues(t.Context(), "a/b"); err == nil || !strings.Contains(err.Error(), "not [31mlogged in") || strings.ContainsFunc(err.Error(), unicode.IsControl) {
		t.Error(err)
	}
}
