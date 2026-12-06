package storage

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A holder that is still working keeps its lock however long it takes. With
// an age-based stale rule, a holder past 30 s lost its lock to the next
// waiter and both wrote.
func TestLockOfALiveHolderIsNeverBroken(t *testing.T) {
	restore := lockWait
	lockWait = 300 * time.Millisecond
	t.Cleanup(func() { lockWait = restore })

	path := filepath.Join(t.TempDir(), "state.json")
	held, release := make(chan struct{}), make(chan struct{})
	go func() {
		_ = withFileLock(path, func() error {
			// Make the lock look ancient, as a long-running holder's would.
			old := time.Now().Add(-time.Hour)
			_ = os.Chtimes(path+".lock", old, old)
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	defer close(release)

	ran := false
	err := withFileLock(path, func() error { ran = true; return nil })
	if ran || err == nil {
		t.Fatalf("a second process took the lock of a live holder (ran=%v, err=%v)", ran, err)
	}
}

// Many waiters find a lock left behind by a dead process at the same moment.
// Exactly one of them may hold it at a time: breaking a stale lock by
// check-then-remove let two waiters both break it and both enter.
func TestLeftoverLockAdmitsOneHolderAtATime(t *testing.T) {
	for round := 0; round < 50; round++ {
		path := filepath.Join(t.TempDir(), "state.json")
		if err := os.WriteFile(path+".lock", []byte("999999\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		_ = os.Chtimes(path+".lock", old, old)

		var inside, most atomic.Int32
		var start, done sync.WaitGroup
		start.Add(1)
		for i := 0; i < 16; i++ {
			done.Add(1)
			go func() {
				defer done.Done()
				start.Wait()
				err := withFileLock(path, func() error {
					n := inside.Add(1)
					for {
						m := most.Load()
						if n <= m || most.CompareAndSwap(m, n) {
							break
						}
					}
					time.Sleep(time.Millisecond)
					inside.Add(-1)
					return nil
				})
				if err != nil {
					t.Errorf("lock: %v", err)
				}
			}()
		}
		start.Done()
		done.Wait()
		if most.Load() != 1 {
			t.Fatalf("round %d: %d holders inside the lock at once", round, most.Load())
		}
	}
}

// A lock is released when its holder finishes, and leaves no file behind.
func TestLockIsReleasedAndRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.json")
	for i := 0; i < 3; i++ {
		if err := withFileLock(path, func() error { return nil }); err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
	}
	if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
		t.Errorf("lock file left behind: %v", err)
	}
}
