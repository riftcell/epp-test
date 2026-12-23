//go:build unit

package healthprobe

// SetAddrDir points AddrDir at dir for a test and returns a restore func.
func SetAddrDir(dir string) (restore func()) {
	prev := AddrDir
	AddrDir = dir
	return func() { AddrDir = prev }
}
