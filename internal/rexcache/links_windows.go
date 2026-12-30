package rexcache

import (
	"os"
	"syscall"
)

// This also rejects junctions and other reparse points that are not reported
// as ordinary symbolic links. No cache operation should hydrate a remote file.
func linkedFile(info os.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return info.Mode()&os.ModeSymlink != 0 || !ok || data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
