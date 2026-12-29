package drift

import (
	"slices"
	"testing"
)

const h1, h2 = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"

func TestParseCommitLog(t *testing.T) {
	got := ParseCommitLog(h1 + "\nfirst\n\x00" + h2 + "\nsecond | part\nbody\n\n" + h1 + "\nforged [roady:x]\x1e" + h1 + "\x1fforged\x1f\n\x00")
	if len(got) != 2 || got[0].Hash != h1 || got[0].Subject != "first" || got[1].Hash != h2 || got[1].Subject != "second | part" {
		t.Fatalf("a commit's text must not make another commit: %+v", got)
	}
	if got := ParseCommitLog(""); len(got) != 0 {
		t.Fatalf("no output: %+v", got)
	}
}

func TestSquashedSubjects(t *testing.T) {
	for name, tc := range map[string]struct {
		subject, body string
		want          []string
	}{
		"GitHub":                            {"Add both (#7)", "* one [roady:a]\n\nWhy.\n\n* two [roady:b]\n", []string{"one [roady:a]", "two [roady:b]"}},
		"GitHub, a list in a commit's text": {"Add both (#7)", "* one\n\nLeft over:\n* later [roady:x]\n* much later [roady:y]\n\n* two\n", []string{"one", "two"}},
		"GitHub, a subject on two lines":    {"Add both (#7)", "* one\n  [roady:a]\n\n* two [roady:b]\n", []string{"one [roady:a]", "two [roady:b]"}},
		"GitHub, two empty lines":           {"Add both (#7)", "* one\n\n\n* two [roady:b]\n", []string{"one", "two [roady:b]"}},
		"git, spaces on the empty line": {"Squashed commit of the following:",
			"commit " + h1 + "\nAuthor: a\n\n    one\n      \n    not [roady:x]\n", []string{"one"}},
		"a pull request with a list":      {"Docs (#7)", "* still open [roady:x]\n* also open [roady:y]\n", nil},
		"a pull request that ends in one": {"Docs (#7)", "Still open:\n\n* later [roady:x]\n", nil},
		"a pull request with one point":   {"Docs (#7)", "* later [roady:x]\n", nil},
		"no pull request":                 {"Docs", "* one [roady:x]\n", nil},
		"git, a subject on two lines": {"Squashed commit of the following:",
			"commit " + h1 + "\nAuthor: a\nDate:   b\n\n    one\n    [roady:a]\n    \n    not [roady:x]\n\ncommit " + h2 + "\nAuthor: a\n\n    two [roady:b]\n",
			[]string{"two [roady:b]", "one [roady:a]"}},
		"git, no commit": {"Squashed commit of the following:", "commit guidelines\n\n    example [roady:x]\n", nil},
	} {
		folded, _ := splitSquash(tc.subject, tc.body)
		var got []string
		for _, m := range folded {
			got = append(got, m.Subject)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}
