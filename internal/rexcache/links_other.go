//go:build !windows

package rexcache

import "os"

func linkedFile(info os.FileInfo) bool { return info.Mode()&os.ModeSymlink != 0 }
