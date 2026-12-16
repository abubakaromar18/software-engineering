//go:build !unix

package vfs

import (
	"io"
	"os"
)

// SyncDir implements FS. Directories cannot be fsynced portably here.
func (OS) SyncDir(string) error { return nil }

// Lock implements FS. There is no portable advisory lock in the standard
// library, so on these platforms the caller must ensure a single process.
func (OS) Lock(name string) (io.Closer, error) {
	return os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o644)
}
