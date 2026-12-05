//go:build windows

package host

// syncDir is a no-op on Windows: FlushFileBuffers is not supported on
// directory handles and returns ERROR_ACCESS_DENIED. The file contents are
// already flushed before the atomic rename.
func syncDir(string) error {
	return nil
}
