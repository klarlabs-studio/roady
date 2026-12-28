package storage

import (
	"os"
	"testing"
)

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

func TestUndoAMerge(t *testing.T) {
	repo := NewFilesystemRepository(t.TempDir())
	if err := repo.Initialize(); err != nil {
		t.Fatal(err)
	}
	path := func(name string) string {
		p, err := repo.ResolvePath(name)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	write := func(name, text string) {
		if err := os.WriteFile(path(name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		data, err := os.ReadFile(path(name))
		if os.IsNotExist(err) {
			return "none"
		} else if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, own := range []bool{true, false} {
		write(PlanFile, "conflict")
		write(StateFile, "conflict")
		log := "a\n<<<<<<< HEAD\nb\n||||||| base\na\n=======\nc\n>>>>>>> topic\n"
		write(EventsFile, log)
		undo, err := repo.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		write(PlanFile, "merged")
		write(TasksFile, "new")
		write(StateFile, "later")
		if err := undo(own); err != nil {
			t.Fatal(err)
		}
		state := "later" // of another process
		if own {
			state = "conflict"
		}
		if got := read(EventsFile); got != log {
			t.Errorf("a log nobody touched: %q", got)
		}
		if read(PlanFile) != "conflict" || read(TasksFile) != "none" || read(StateFile) != state {
			t.Errorf("own state %v: %q %q %q", own, read(PlanFile), read(TasksFile), read(StateFile))
		}
	}
}
