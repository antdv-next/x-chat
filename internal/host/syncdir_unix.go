//go:build !windows

package host

import "os"

// syncDir flushes directory metadata after an atomic rename so the new name
// survives a crash.
func syncDir(dir string) error {
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer handle.Close()
	return handle.Sync()
}
