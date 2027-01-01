package storage

// TryFileLock takes the lock on path+".lock" without waiting. unlock is nil
// unless held.
func TryFileLock(path string) (unlock func(), held bool) {
	lock := path + ".lock"
	f, held, err := acquire(lock)
	if err != nil || !held {
		return nil, false
	}
	return func() { release(f, lock) }, true
}
