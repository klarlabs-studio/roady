package storage

import "testing"

func TestJoiningLogs(t *testing.T) {
	// With merge.conflictStyle=diff3 git shows the common version as well. An
	// event neither side has any more must not come back.
	stopped := "a\n<<<<<<< HEAD\nb1\n||||||| base\nb0\n=======\nb2\n>>>>>>> topic\nlate\n"
	if got := string(unionLines([]byte("a\nb1\n"), []byte("a\nb2\n"), withoutMarkers([]byte(stopped)))); got != "a\nb1\nb2\nlate\n" {
		t.Errorf("%q", got)
	}
	// Twice on one side stays twice: the audit has to report it.
	if got := string(unionLines([]byte("a\na\n"), []byte("a\nb\n"))); got != "a\na\nb\n" {
		t.Errorf("%q", got)
	}
}
